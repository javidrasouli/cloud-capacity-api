package httpdep

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

const maxResponseBytes = 1 << 20

type Client struct {
	baseURL  *url.URL
	http     *http.Client
	attempts int
	backoff  time.Duration
}

func New(rawURL string, httpClient *http.Client, attempts int, backoff time.Duration) (*Client, error) {
	baseURL, err := url.Parse(rawURL)
	if err != nil || baseURL.Scheme == "" || baseURL.Host == "" {
		return nil, fmt.Errorf("invalid dependency URL %q", rawURL)
	}
	if httpClient == nil {
		return nil, errors.New("http client is required")
	}
	if attempts < 1 {
		return nil, errors.New("dependency retry attempts must be at least 1")
	}
	if backoff <= 0 {
		return nil, errors.New("dependency retry backoff must be positive")
	}
	return &Client{baseURL: baseURL, http: httpClient, attempts: attempts, backoff: backoff}, nil
}

func (c *Client) Reserve(ctx context.Context, in ports.WalletAuthorization) (bool, error) {
	var out struct {
		Reserved bool `json:"reserved"`
	}
	status, err := c.post(ctx, "/v1/wallet/reservations", in, &out)
	if err != nil {
		return false, err
	}
	if status == http.StatusPaymentRequired || status == http.StatusUnprocessableEntity {
		return false, nil
	}
	if status != http.StatusOK {
		return false, fmt.Errorf("%w: wallet returned HTTP %d", ports.ErrDependencyUnavailable, status)
	}
	return out.Reserved, nil
}

func (c *Client) Notify(ctx context.Context, in ports.WalletOutcome) error {
	status, err := c.post(ctx, "/v1/wallet/reservations/outcome", in, nil)
	if err != nil {
		return err
	}
	if status >= 200 && status < 300 {
		return nil
	}
	return fmt.Errorf("%w: wallet returned HTTP %d", ports.ErrDependencyUnavailable, status)
}

func (c *Client) Provision(ctx context.Context, in ports.ProvisionRequest) (ports.ProvisionResult, error) {
	var out struct {
		ExternalResourceID string `json:"external_resource_id"`
	}
	status, body, err := c.postWithBody(ctx, "/v1/resources/provision", in, &out)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return ports.ProvisionResult{}, fmt.Errorf("%w: %v", ports.ErrProvisionAmbiguous, err)
		}
		return ports.ProvisionResult{}, err
	}
	if status >= 200 && status < 300 {
		if out.ExternalResourceID == "" {
			return ports.ProvisionResult{}, fmt.Errorf("%w: provisioner omitted external_resource_id", ports.ErrProvisionAmbiguous)
		}
		return ports.ProvisionResult{ExternalResourceID: out.ExternalResourceID}, nil
	}
	if status == http.StatusConflict {
		if out.ExternalResourceID != "" {
			return ports.ProvisionResult{ExternalResourceID: out.ExternalResourceID}, nil
		}
		looked, lookErr := c.Lookup(ctx, ports.ResourceLookupRequest{
			AllocationID: in.AllocationID, CustomerID: in.CustomerID,
			ProductID: in.ProductID, RegionID: in.RegionID,
		})
		if lookErr != nil {
			return ports.ProvisionResult{}, fmt.Errorf("%w: conflict without resource id: %v", ports.ErrProvisionAmbiguous, lookErr)
		}
		if looked.Outcome == ports.ResourceExists && looked.ExternalResourceID != "" {
			return ports.ProvisionResult{ExternalResourceID: looked.ExternalResourceID}, nil
		}
		return ports.ProvisionResult{}, fmt.Errorf("%w: provisioner conflict (body=%s)", ports.ErrProvisionAmbiguous, truncate(string(body), 200))
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
		return ports.ProvisionResult{}, fmt.Errorf("%w: provisioner returned HTTP %d", ports.ErrProvisionPermanent, status)
	}
	return ports.ProvisionResult{}, fmt.Errorf("%w: provisioner returned HTTP %d", ports.ErrDependencyUnavailable, status)
}

func (c *Client) Lookup(ctx context.Context, in ports.ResourceLookupRequest) (ports.ResourceLookupResult, error) {
	if in.AllocationID == "" {
		return ports.ResourceLookupResult{Outcome: ports.ResourceUnknown}, fmt.Errorf("allocation_id is required")
	}
	path := "/v1/resources/by-allocation/" + url.PathEscape(in.AllocationID)
	status, body, err := c.get(ctx, path)
	if err != nil {
		return ports.ResourceLookupResult{Outcome: ports.ResourceUnknown}, err
	}
	switch {
	case status >= 200 && status < 300:
		var out struct {
			ExternalResourceID string `json:"external_resource_id"`
			Exists             *bool  `json:"exists"`
			Outcome            string `json:"outcome"`
		}
		if len(body) > 0 {
			_ = json.Unmarshal(body, &out)
		}
		if out.Outcome == string(ports.ResourceNotFound) || (out.Exists != nil && !*out.Exists) {
			return ports.ResourceLookupResult{Outcome: ports.ResourceNotFound}, nil
		}
		if out.Outcome == string(ports.ResourceUnknown) {
			return ports.ResourceLookupResult{Outcome: ports.ResourceUnknown}, nil
		}
		id := out.ExternalResourceID
		if id == "" && in.ExternalResourceID != "" {
			id = in.ExternalResourceID
		}
		if id == "" {
			return ports.ResourceLookupResult{Outcome: ports.ResourceUnknown}, nil
		}
		return ports.ResourceLookupResult{Outcome: ports.ResourceExists, ExternalResourceID: id}, nil
	case status == http.StatusNotFound:
		return ports.ResourceLookupResult{Outcome: ports.ResourceNotFound}, nil
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return ports.ResourceLookupResult{Outcome: ports.ResourceUnknown}, nil
	case status >= 500 || status == http.StatusTooManyRequests:
		return ports.ResourceLookupResult{Outcome: ports.ResourceUnknown}, fmt.Errorf("%w: lookup HTTP %d", ports.ErrDependencyUnavailable, status)
	default:
		return ports.ResourceLookupResult{Outcome: ports.ResourceUnknown}, nil
	}
}

func (c *Client) post(ctx context.Context, path string, input, output any) (int, error) {
	status, _, err := c.postWithBody(ctx, path, input, output)
	return status, err
}

func (c *Client) postWithBody(ctx context.Context, path string, input, output any) (int, []byte, error) {
	body, err := json.Marshal(input)
	if err != nil {
		return 0, nil, err
	}
	endpoint := c.baseURL.ResolveReference(&url.URL{Path: path})
	var lastErr error
	var lastBody []byte
	for attempt := 0; attempt < c.attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return 0, nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		if key := idempotencyKey(input); key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		resp, err := c.http.Do(req)
		if err != nil {
			lastErr = err
		} else {
			responseBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
			_ = resp.Body.Close()
			lastBody = responseBody
			if readErr != nil {
				lastErr = readErr
			} else if retryableStatus(resp.StatusCode) {
				lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			} else {
				if output != nil && len(responseBody) > 0 {
					_ = json.Unmarshal(responseBody, output)
				}
				return resp.StatusCode, responseBody, nil
			}
		}
		if attempt+1 < c.attempts {
			delay := c.backoff * time.Duration(1<<attempt)
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return 0, lastBody, ctx.Err()
			case <-timer.C:
			}
		}
	}
	return 0, lastBody, fmt.Errorf("%w: post %s failed: %v", ports.ErrDependencyUnavailable, path, lastErr)
}

func (c *Client) get(ctx context.Context, path string) (int, []byte, error) {
	endpoint := c.baseURL.ResolveReference(&url.URL{Path: path})
	var lastErr error
	for attempt := 0; attempt < c.attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return 0, nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
		if err != nil {
			return 0, nil, err
		}
		resp, err := c.http.Do(req)
		if err != nil {
			lastErr = err
		} else {
			responseBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
			_ = resp.Body.Close()
			if readErr != nil {
				lastErr = readErr
			} else if retryableStatus(resp.StatusCode) {
				lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			} else {
				return resp.StatusCode, responseBody, nil
			}
		}
		if attempt+1 < c.attempts {
			timer := time.NewTimer(c.backoff * time.Duration(1<<attempt))
			select {
			case <-ctx.Done():
				timer.Stop()
				return 0, nil, ctx.Err()
			case <-timer.C:
			}
		}
	}
	return 0, nil, fmt.Errorf("%w: get %s failed: %v", ports.ErrDependencyUnavailable, path, lastErr)
}

func idempotencyKey(input any) string {
	switch request := input.(type) {
	case ports.WalletAuthorization:
		return request.AllocationID + ":" + strconv.Itoa(request.Attempt)
	case ports.WalletOutcome:
		return request.AllocationID + ":" + request.Outcome + ":" + strconv.Itoa(request.Attempt)
	case ports.ProvisionRequest:
		return request.AllocationID
	default:
		return ""
	}
}

func retryableStatus(status int) bool {
	return status == http.StatusTooManyRequests || status >= 500
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n]
}
