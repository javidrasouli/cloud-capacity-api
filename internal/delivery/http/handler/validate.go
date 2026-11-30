package handler

import (
	"strconv"
	"strings"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
)

const (
	defaultPageLimit = 50
	maxPageLimit     = 200
)

func pageLimit(raw string, present bool) (int, error) {
	if !present {
		return defaultPageLimit, nil
	}

	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 {
		return 0, model.ErrPageLimit
	}
	if value == 0 {
		return defaultPageLimit, nil
	}
	if value > maxPageLimit {
		return maxPageLimit, nil
	}

	return value, nil
}

func requireIdempotencyKey(raw string) (string, error) {
	key := strings.TrimSpace(raw)
	if key == "" {
		return "", model.ErrIdempotencyKeyMissing
	}
	if err := model.ValidateIdempotencyKey(key); err != nil {
		return "", err
	}
	return key, nil
}

func requireCustomerID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if err := model.ValidateCustomerID(id); err != nil {
		return "", err
	}
	return id, nil
}

func requireProductID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if err := model.ValidateProductID(id); err != nil {
		return "", err
	}
	return id, nil
}

func requireAllocationID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if err := model.ValidateAllocationID(id); err != nil {
		return "", err
	}
	return id, nil
}

func requireClientRequestID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if err := model.ValidateClientRequestID(id); err != nil {
		return "", err
	}
	return id, nil
}

func optionalCustomerID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", nil
	}
	return requireCustomerID(id)
}

func optionalProductID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", nil
	}
	return requireProductID(id)
}

func requireRegionID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", model.ErrInvalidID.WithArgs("region_id")
	}
	if err := model.ValidateRegionID(id); err != nil {
		return "", err
	}
	return id, nil
}

func optionalRegionID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", nil
	}
	return requireRegionID(id)
}
