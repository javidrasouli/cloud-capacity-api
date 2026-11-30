package worker

import "time"

type ProvisionConfig struct {
	Interval      time.Duration
	BatchSize     int
	Concurrency   int
	Timeout       time.Duration
	LeaseDuration time.Duration
	RetryInitial  time.Duration
	RetryMax      time.Duration
}

type ReconcileConfig struct {
	Enabled     bool
	DailyTime   string
	Interval    time.Duration
	BatchSize   int
	Concurrency int
	Timeout     time.Duration
}

type SweepConfig struct {
	Interval time.Duration
	Timeout  time.Duration
	Limit    int
}

type Config struct {
	Provision ProvisionConfig
	Reconcile ReconcileConfig
	Sweep     SweepConfig
}
