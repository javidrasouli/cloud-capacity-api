package model

import "strings"

// ResourceKind names a capacity pool. Amounts are always integers in Unit()
// so reservation math never uses floating point.
type ResourceKind string

const (
	KindCPU               ResourceKind = "cpu"                // millicores
	KindRAM               ResourceKind = "ram"                // MiB
	KindStorage           ResourceKind = "storage"            // GiB
	KindGPU               ResourceKind = "gpu"                // whole devices
	KindPublicIP          ResourceKind = "public_ip"          // addresses
	KindManagedPostgres   ResourceKind = "managed_postgres"   // database instances
	KindManagedKubernetes ResourceKind = "managed_kubernetes" // cluster control planes
)

// SupplyMode is how a pool may be carved up.
//
// Divisible pools are a fungible budget: any positive integer amount up to
// the remainder can be reserved (CPU, RAM, storage).
// Discrete pools are counted devices: a reservation must be a multiple of the
// pool quantum, which is one whole device unless a future slice size is set.
type SupplyMode string

const (
	ModeDivisible SupplyMode = "divisible"
	ModeDiscrete  SupplyMode = "discrete"
)

func (k ResourceKind) Valid() bool {
	switch k {
	case KindCPU, KindRAM, KindStorage, KindGPU, KindPublicIP, KindManagedPostgres, KindManagedKubernetes:
		return true
	default:
		return false
	}
}

func (k ResourceKind) DefaultMode() SupplyMode {
	switch k {
	case KindGPU, KindPublicIP, KindManagedPostgres, KindManagedKubernetes:
		return ModeDiscrete
	default:
		return ModeDivisible
	}
}

func (k ResourceKind) Unit() string {
	switch k {
	case KindCPU:
		return "millicores"
	case KindRAM:
		return "MiB"
	case KindStorage:
		return "GiB"
	case KindGPU:
		return "devices"
	case KindPublicIP:
		return "addresses"
	case KindManagedPostgres, KindManagedKubernetes:
		return "instances"
	default:
		return "units"
	}
}

func ParseKind(s string) (ResourceKind, error) {
	k := ResourceKind(strings.TrimSpace(s))
	if !k.Valid() {
		return "", ErrInvalidResourceKind.WithArgs(s)
	}
	return k, nil
}

func (m SupplyMode) Valid() bool {
	return m == ModeDivisible || m == ModeDiscrete
}

// Region is one geographic site. A single allocation never spans regions:
// the region is the consistency and scaling boundary.
type Region struct {
	ID   string
	Name string
}

func NewRegion(id, name string) (Region, error) {
	id = strings.TrimSpace(id)
	name = strings.TrimSpace(name)
	if err := validateID(id, "region_id"); err != nil {
		return Region{}, err
	}
	if name == "" || len(name) > 200 {
		return Region{}, ErrRegionNameInvalid
	}
	return Region{ID: id, Name: name}, nil
}

// Pool is the physical (or logically capped) supply of one resource in one region.
// Available = Total - Reserved - Allocated. Reserved is held, Allocated is committed.
type Pool struct {
	RegionID  string
	Kind      ResourceKind
	Mode      SupplyMode
	Quantum   int64
	Total     int64
	Reserved  int64
	Allocated int64
	Version   int64
}

func NewPool(regionID string, kind ResourceKind, mode SupplyMode, quantum, total int64) (Pool, error) {
	regionID = strings.TrimSpace(regionID)
	if err := validateID(regionID, "region_id"); err != nil {
		return Pool{}, err
	}
	if !kind.Valid() {
		return Pool{}, ErrInvalidResourceKind.WithArgs(string(kind))
	}
	if mode == "" {
		mode = kind.DefaultMode()
	}
	if !mode.Valid() {
		return Pool{}, ErrInvalidSupplyMode
	}
	if quantum < 0 {
		return Pool{}, ErrPoolQuantumInvalid
	}
	if quantum == 0 {
		quantum = 1
	}
	if total < 0 {
		return Pool{}, ErrPoolTotalInvalid
	}
	return Pool{
		RegionID: regionID,
		Kind:     kind,
		Mode:     mode,
		Quantum:  quantum,
		Total:    total,
	}, nil
}

func (p Pool) Available() int64 {
	return p.Total - p.Reserved - p.Allocated
}

// WithTotal changes the physical cap. Shrinking below already reserved or
// committed capacity is refused so an operator cannot manufacture an oversell.
func (p Pool) WithTotal(total int64) (Pool, error) {
	if total < 0 {
		return p, ErrPoolTotalInvalid
	}
	if total < p.Reserved+p.Allocated {
		return p, ErrPoolTotalBelowUsage.WithArgs(p.RegionID, string(p.Kind))
	}
	p.Total = total
	p.Version++
	return p, nil
}
