package model

import "time"

// Status lifecycle:
//
//	held → committed → allocated → released
//	held → cancelled | expired
//
// Pool.Allocated covers both committed and allocated rows.
// committed → allocated does not change counters.
type Status string

const (
	StatusHeld      Status = "held"
	StatusCommitted Status = "committed"
	StatusAllocated Status = "allocated"
	StatusCancelled Status = "cancelled"
	StatusExpired   Status = "expired"
	StatusReleased  Status = "released"
)

func (s Status) Valid() bool {
	switch s {
	case StatusHeld, StatusCommitted, StatusAllocated, StatusCancelled, StatusExpired, StatusReleased:
		return true
	default:
		return false
	}
}

// Line freezes product recipe amounts at reserve time.
type Line struct {
	Kind   ResourceKind `json:"kind"`
	Amount int64        `json:"amount"`
}

// Allocation is one customer × product × quantity request.
// Provisioning lease/retry fields live on the same row.
type Allocation struct {
	ID              string
	CustomerID      string
	ProductID       string
	RegionID        string
	Quantity        int
	Status          Status
	ClientRequestID string
	Lines           []Line
	Metadata        map[string]string
	ExpiresAt       time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time

	ExternalResourceID string
	WalletAttempt      int
	ProvisionAttempts  int
	NextRetryAt        *time.Time
	LastProvisionError string
	LeaseUntil         *time.Time
	LeaseToken         string
	ProvisionedAt      *time.Time
}

func (a *Allocation) Commit() error {
	switch a.Status {
	case StatusCommitted, StatusAllocated:
		return nil
	case StatusHeld:
		a.Status = StatusCommitted
		return nil
	default:
		return ErrCannotCommit.WithArgs(string(a.Status))
	}
}

func (a *Allocation) Cancel() error {
	switch a.Status {
	case StatusCancelled:
		return nil
	case StatusHeld:
		a.Status = StatusCancelled
		return nil
	default:
		return ErrCannotCancel.WithArgs(string(a.Status))
	}
}

func (a *Allocation) Expire() error {
	switch a.Status {
	case StatusExpired:
		return nil
	case StatusHeld:
		a.Status = StatusExpired
		return nil
	default:
		return ErrCannotExpire.WithArgs(string(a.Status))
	}
}

func (a *Allocation) Release() error {
	switch a.Status {
	case StatusReleased:
		return nil
	case StatusAllocated, StatusCommitted:
		a.Status = StatusReleased
		a.NextRetryAt = nil
		a.LastProvisionError = ""
		a.LeaseUntil = nil
		a.LeaseToken = ""
		return nil
	default:
		return ErrCannotRelease.WithArgs(string(a.Status))
	}
}

func (a Allocation) SameIntent(productID string, quantity int, metadata map[string]string) bool {
	if a.ProductID != productID || a.Quantity != quantity {
		return false
	}
	return metadataEqual(a.Metadata, metadata)
}

func metadataEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// TruncateErr shortens error text persisted on allocation rows.
func TruncateErr(msg string, max int) string {
	if max <= 0 || len(msg) <= max {
		return msg
	}
	return msg[:max]
}
