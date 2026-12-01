//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type apiClient struct {
	base string
	http *http.Client
}

func newAPIClient(base string) *apiClient {
	return &apiClient{base: strings.TrimRight(base, "/"), http: &http.Client{Timeout: 30 * time.Second}}
}

type reserveBody struct {
	CustomerID      string `json:"customer_id"`
	ProductID       string `json:"product_id"`
	Quantity        int    `json:"quantity"`
	ClientRequestID string `json:"client_request_id"`
}

type lifecycleBody struct {
	CustomerID string `json:"customer_id"`
}

type allocationResp struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type poolResp struct {
	Kind      string `json:"kind"`
	Reserved  int64  `json:"reserved"`
	Allocated int64  `json:"allocated"`
	Total     int64  `json:"total"`
	Available int64  `json:"available"`
}

type poolListResp struct {
	Pools []poolResp `json:"pools"`
}

type httpResult struct {
	Status int
	Header http.Header
	Body   []byte
}

func (c *apiClient) reserve(customerID, productID, clientReq, idemKey string, quantity int) httpResult {
	body, _ := json.Marshal(reserveBody{
		CustomerID:      customerID,
		ProductID:       productID,
		Quantity:        quantity,
		ClientRequestID: clientReq,
	})
	req, _ := http.NewRequest(http.MethodPost, c.base+"/v1/allocations?lang=en", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", idemKey)
	return c.do(req)
}

func (c *apiClient) commit(customerID, allocationID, idemKey string) httpResult {
	body, _ := json.Marshal(lifecycleBody{CustomerID: customerID})
	req, _ := http.NewRequest(http.MethodPost, c.base+fmt.Sprintf("/v1/allocations/%s/commit?lang=en", allocationID), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", idemKey)
	return c.do(req)
}

func (c *apiClient) cancel(customerID, allocationID, idemKey string) httpResult {
	body, _ := json.Marshal(lifecycleBody{CustomerID: customerID})
	req, _ := http.NewRequest(http.MethodPost, c.base+fmt.Sprintf("/v1/allocations/%s/cancel?lang=en", allocationID), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", idemKey)
	return c.do(req)
}

func (c *apiClient) release(customerID, allocationID, idemKey string) httpResult {
	body, _ := json.Marshal(lifecycleBody{CustomerID: customerID})
	req, _ := http.NewRequest(http.MethodPost, c.base+fmt.Sprintf("/v1/allocations/%s/release?lang=en", allocationID), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", idemKey)
	return c.do(req)
}

func (c *apiClient) internalRelease(customerID, allocationID, idemKey, actor string) httpResult {
	body, _ := json.Marshal(lifecycleBody{CustomerID: customerID})
	req, _ := http.NewRequest(http.MethodPost, c.base+fmt.Sprintf("/internal/allocations/%s/release?lang=en", allocationID), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", idemKey)
	req.Header.Set("X-Actor", actor)
	return c.do(req)
}

func (c *apiClient) getAllocation(customerID, allocationID string) httpResult {
	req, _ := http.NewRequest(http.MethodGet, c.base+fmt.Sprintf("/v1/allocations/%s?customer_id=%s&lang=en", allocationID, customerID), nil)
	return c.do(req)
}

func (c *apiClient) sweep(limit int) httpResult {
	body := fmt.Sprintf(`{"limit":%d}`, limit)
	req, _ := http.NewRequest(http.MethodPost, c.base+"/v1/admin/sweep?lang=en", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return c.do(req)
}

func (c *apiClient) listPools(regionID string) httpResult {
	req, _ := http.NewRequest(http.MethodGet, c.base+fmt.Sprintf("/v1/admin/pools?region_id=%s&lang=en", regionID), nil)
	return c.do(req)
}

func (c *apiClient) patchPoolTotal(regionID, kind string, total int64) httpResult {
	body := fmt.Sprintf(`{"total":%d}`, total)
	req, _ := http.NewRequest(http.MethodPatch, c.base+fmt.Sprintf("/v1/admin/pools/%s/%s?lang=en", regionID, kind), strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return c.do(req)
}

func (c *apiClient) do(req *http.Request) httpResult {
	resp, err := c.http.Do(req)
	if err != nil {
		return httpResult{Status: 0, Body: []byte(err.Error())}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return httpResult{Status: resp.StatusCode, Header: resp.Header, Body: raw}
}

func decodeAllocation(res httpResult) (allocationResp, error) {
	var out allocationResp
	err := json.Unmarshal(res.Body, &out)
	return out, err
}

func decodePools(res httpResult) ([]poolResp, error) {
	var out poolListResp
	if err := json.Unmarshal(res.Body, &out); err != nil {
		return nil, err
	}
	return out.Pools, nil
}
