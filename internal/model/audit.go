package model

import "time"

// AuditEvent is an append-only fact about a decision. After a crash the
// committed events are the explanation of what the system did; a transaction
// that did not commit leaves no event.
type AuditEvent struct {
	ID           string
	AllocationID string
	CustomerID   string
	Type         string
	Actor        string
	At           time.Time
	Detail       map[string]string
}

const (
	EventHeld      = "allocation.held"
	EventCommitted = "allocation.committed"
	EventAllocated = "allocation.allocated"
	EventCancelled = "allocation.cancelled"
	EventExpired   = "allocation.expired"
	EventReleased  = "allocation.released"
	EventRejected  = "allocation.rejected"
)
