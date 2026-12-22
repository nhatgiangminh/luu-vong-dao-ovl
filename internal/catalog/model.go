package catalog

import "time"

// Rates stores cross-currency conversion ratios normalized to Exalted Orbs.
type Rates struct {
	ExaltedPerDivine float64 `json:"exaltedPerDivine"`
	ExaltedPerChaos  float64 `json:"exaltedPerChaos"`
}

// Entry represents one standardized item valuation inside the local Price Catalog.
type Entry struct {
	Name         string  `json:"name"`
	BaseType     string  `json:"baseType,omitempty"`
	Category     string  `json:"category"`
	ExaltedValue float64 `json:"exaltedValue"`
}

// Snapshot is the persisted, provider-agnostic Price Catalog for a single league.
type Snapshot struct {
	League    string    `json:"league"`
	Source    string    `json:"source"`
	UpdatedAt time.Time `json:"updatedAt"`
	Rates     Rates     `json:"rates"`
	Entries   []Entry   `json:"entries"`
}

// LookupResult describes an in-memory Quick Check valuation against the Price Catalog.
type LookupResult struct {
	Found          bool
	Name           string
	UnitExalted    float64
	TotalExalted   float64
	StackSize      int
	MatchedByBase  bool
	MinExalted     float64
	MaxExalted     float64
	BaseCandidates int
}
