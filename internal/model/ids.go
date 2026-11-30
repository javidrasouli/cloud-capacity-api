package model

import (
	"regexp"
	"strings"
)

// IDs are chosen so they are safe in URLs and logs. Customer-generated
// request ids share the same alphabet.
var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

func validateID(id, field string) error {
	if !idPattern.MatchString(id) {
		return ErrInvalidID.WithArgs(field)
	}
	return nil
}

// ValidateClientRequestID is required on every capacity request. It is the
// stable handle a client keeps before the call, so a lost response can be
// reconciled even after the idempotency record itself expires.
func ValidateClientRequestID(id string) error {
	return validateID(strings.TrimSpace(id), "client_request_id")
}

// ValidateIdempotencyKey checks the key clients send on every mutation.
func ValidateIdempotencyKey(key string) error {
	return validateID(strings.TrimSpace(key), "idempotency_key")
}

// ValidateCustomerID checks a caller-supplied customer id.
func ValidateCustomerID(id string) error {
	return validateID(strings.TrimSpace(id), "customer_id")
}

// ValidateProductID checks a caller-supplied product id.
func ValidateProductID(id string) error {
	return validateID(strings.TrimSpace(id), "product_id")
}

// ValidateRegionID checks a caller-supplied region id.
func ValidateRegionID(id string) error {
	return validateID(strings.TrimSpace(id), "region_id")
}

// ValidateAllocationID checks an allocation id.
func ValidateAllocationID(id string) error {
	return validateID(strings.TrimSpace(id), "allocation_id")
}

// NormalizeMetadata bounds free-form labels stored with a request.
func NormalizeMetadata(in map[string]string) (map[string]string, error) {
	if len(in) == 0 {
		return nil, nil
	}
	if len(in) > 20 {
		return nil, ErrMetadataTooLarge
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		k = strings.TrimSpace(k)
		if k == "" || len(k) > 64 || strings.ContainsAny(k, " \t\r\n") {
			return nil, ErrMetadataKeyInvalid
		}
		if len(v) > 256 {
			return nil, ErrMetadataValueInvalid
		}
		out[k] = v
	}
	return out, nil
}
