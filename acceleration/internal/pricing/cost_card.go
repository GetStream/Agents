package pricing

import (
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
)

// CostCardEntry is one private operator vendor-cost schedule entry for a cost_card + model
// tuple. It is intentionally separate from customer sell Price entries so negotiating or
// changing a vendor account's rates never mutates customer-facing Prices or SKUs.
type CostCardEntry struct {
	CostCard  string            `yaml:"cost_card" json:"cost_card"`
	Modality  string            `yaml:"modality" json:"modality"`
	Provider  string            `yaml:"provider" json:"provider"`
	Model     string            `yaml:"model" json:"model"`
	Region    string            `yaml:"region" json:"region"`
	When      map[string]string `yaml:"when,omitempty" json:"when,omitempty"`
	Rates     map[Meter]Rate    `yaml:"rates,omitempty" json:"rates,omitempty"`
	Tiers     []Tier            `yaml:"tiers,omitempty" json:"tiers,omitempty"`
	Withdrawn bool              `yaml:"withdrawn,omitempty" json:"withdrawn,omitempty"`
	Version   string            `yaml:"version,omitempty" json:"version,omitempty"`
}

// CostItem identifies one unit of operator vendor cost on a concrete compiled binding's
// private CostCard.
type CostItem struct {
	CostCard   string
	Modality   string
	Provider   string
	Model      string
	Region     string
	Attributes map[string]string
}

// CostQuote is the operator's vendor cost for one unit of work under its binding's CostCard.
type CostQuote struct {
	VendorCostMicros int64
	CostCard         string
	Version          string
	Matched          bool
	Withdrawn        bool
}

// CostPricer prices internal operator vendor cost from private Cost Cards.
type CostPricer interface {
	QuoteCost(item CostItem, used Quantities) CostQuote
	CoversCost(item CostItem) bool
}

type costKey struct {
	costCard, modality, provider, model, region string
}

func costKeyOf(item CostItem) costKey {
	return costKey{item.CostCard, item.Modality, item.Provider, item.Model, item.Region}
}

func costKeyOfEntry(entry CostCardEntry) costKey {
	return costKey{entry.CostCard, entry.Modality, entry.Provider, entry.Model, entry.Region}
}

// CostList is an immutable snapshot of private operator Cost Card entries.
type CostList struct {
	version string
	entries map[costKey][]CostCardEntry
	logger  *slog.Logger
}

// NewCostList validates entries and compiles an immutable CostList.
func NewCostList(version string, entries []CostCardEntry, logger *slog.Logger) (*CostList, error) {
	if logger == nil {
		logger = slog.Default()
	}
	list := &CostList{
		version: version,
		entries: map[costKey][]CostCardEntry{},
		logger:  logger,
	}
	for _, entry := range entries {
		if err := ValidateCostCardEntry(entry); err != nil {
			return nil, err
		}
		k := costKeyOfEntry(entry)
		for _, other := range list.entries[k] {
			if ambiguous(entry.When, other.When) {
				return nil, fmt.Errorf("cost card %q: entries for %s/%s/%s (%s) have ambiguous when conditions",
					entry.CostCard, entry.Modality, entry.Provider, entry.Model, entry.Region)
			}
		}
		cloned := entry
		cloned.When = maps.Clone(entry.When)
		cloned.Rates = maps.Clone(entry.Rates)
		if len(entry.Tiers) > 0 {
			cloned.Tiers = make([]Tier, len(entry.Tiers))
			for i, tier := range entry.Tiers {
				cloned.Tiers[i] = Tier{AboveInputTokens: tier.AboveInputTokens, Rates: maps.Clone(tier.Rates)}
			}
		}
		list.entries[k] = append(list.entries[k], cloned)
	}
	return list, nil
}

// ValidateCostCardEntry validates one private Cost Card entry.
func ValidateCostCardEntry(entry CostCardEntry) error {
	if strings.TrimSpace(entry.CostCard) == "" {
		return fmt.Errorf("cost card entry must name a cost_card")
	}
	if entry.Modality == "" || entry.Provider == "" || entry.Model == "" {
		return fmt.Errorf("cost card %q: modality, provider and model are required", entry.CostCard)
	}
	if !ValidRegion(entry.Region) {
		return fmt.Errorf("cost card %q: %w", entry.CostCard, ErrRegion)
	}
	if entry.Withdrawn {
		return nil
	}
	synth := Entry{
		Modality: entry.Modality,
		Provider: entry.Provider,
		Model:    entry.Model,
		Region:   entry.Region,
		Rates:    entry.Rates,
		Tiers:    entry.Tiers,
	}
	if err := validateRates(synth, entry.Rates); err != nil {
		return err
	}
	for _, tier := range entry.Tiers {
		if tier.AboveInputTokens <= 0 {
			return fmt.Errorf("cost card %q: tier threshold must be positive", entry.CostCard)
		}
		if err := validateRates(synth, tier.Rates); err != nil {
			return err
		}
	}
	return nil
}

func (l *CostList) match(item CostItem) (CostCardEntry, bool) {
	if l == nil || item.CostCard == "" {
		return CostCardEntry{}, false
	}
	var found CostCardEntry
	ok := false
	for _, entry := range l.entries[costKeyOf(item)] {
		if !holds(entry.When, item.Attributes) {
			continue
		}
		if !ok || len(entry.When) > len(found.When) {
			found, ok = entry, true
		}
	}
	return found, ok
}

// CoversCost reports whether the list has a non-withdrawn entry for item.
func (l *CostList) CoversCost(item CostItem) bool {
	entry, ok := l.match(item)
	return ok && !entry.Withdrawn
}

// QuoteCost calculates vendor cost using the exact same rate, tier, fallback and rounding
// rules as List.Quote, without ever consulting or mutating customer sell Prices.
func (l *CostList) QuoteCost(item CostItem, used Quantities) CostQuote {
	if l == nil || item.CostCard == "" {
		return CostQuote{}
	}
	entry, ok := l.match(item)
	if !ok {
		return CostQuote{CostCard: item.CostCard}
	}
	ver := entry.Version
	if ver == "" {
		ver = l.version
	}
	if entry.Withdrawn {
		return CostQuote{
			CostCard:  entry.CostCard,
			Version:   ver,
			Matched:   false,
			Withdrawn: true,
		}
	}
	norm := split(used, entry.Rates)
	var prompt int64
	for _, meter := range InputMeters {
		prompt += norm[meter]
	}
	base, _, _ := costAt(tierOf(entry.Rates, entry.Tiers, prompt), norm)
	return CostQuote{
		VendorCostMicros: roundHalfUp(base),
		CostCard:         entry.CostCard,
		Version:          ver,
		Matched:          true,
	}
}

// ActiveCostList holds an atomically swappable immutable *CostList snapshot so live cost
// reloads never split rates mid-stream for callers that pin Snapshot() at stream start.
type ActiveCostList struct {
	current atomic.Pointer[CostList]
}

// NewActiveCostList initializes an ActiveCostList with initial (or an empty list if nil).
func NewActiveCostList(initial *CostList) *ActiveCostList {
	if initial == nil {
		initial, _ = NewCostList("", nil, nil)
	}
	active := &ActiveCostList{}
	active.current.Store(initial)
	return active
}

// Snapshot returns the currently active immutable *CostList snapshot.
func (a *ActiveCostList) Snapshot() *CostList {
	if a == nil {
		return nil
	}
	return a.current.Load()
}

// Swap atomically replaces the active *CostList snapshot.
func (a *ActiveCostList) Swap(next *CostList) {
	if a == nil || next == nil {
		return
	}
	a.current.Store(next)
}

// QuoteCost implements CostPricer against the current snapshot.
func (a *ActiveCostList) QuoteCost(item CostItem, used Quantities) CostQuote {
	return a.Snapshot().QuoteCost(item, used)
}

// CoversCost implements CostPricer against the current snapshot.
func (a *ActiveCostList) CoversCost(item CostItem) bool {
	return a.Snapshot().CoversCost(item)
}

// CostCards returns the sorted unique cost card names present in the list.
func (l *CostList) CostCards() []string {
	if l == nil {
		return nil
	}
	seen := map[string]struct{}{}
	for k := range l.entries {
		seen[k.costCard] = struct{}{}
	}
	return slices.Sorted(maps.Keys(seen))
}
