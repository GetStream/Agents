package ledger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/uptrace/bun"

	"github.com/GetStream/Vision-Agents/acceleration/internal/usage"
)

// TierFile is an operator's list of tiers. Each start brings the tier rows in line with it.
// Amounts are micros; a setting left out is no limit.
type TierFile struct {
	Tiers []usage.Tier `json:"tiers"`
}

// ReadTierFile reads and checks the tier file at path. A file that does not parse, names a
// tier twice, or holds a tier SetTier would refuse is an error naming the file and the tier.
func ReadTierFile(path string) (*TierFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("ledger: tier file %s: %w", path, err)
	}
	file, err := ParseTierFile(data)
	if err != nil {
		return nil, fmt.Errorf("ledger: tier file %s: %w", path, err)
	}
	return file, nil
}

// ParseTierFile parses and checks a tier file. A field it does not know is an error: a
// setting misspelt would otherwise be no limit.
func ParseTierFile(data []byte) (*TierFile, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var file TierFile
	if err := decoder.Decode(&file); err != nil {
		return nil, err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, errors.New("the file holds more than one JSON value")
	}
	seen := make(map[string]bool, len(file.Tiers))
	for i, tier := range file.Tiers {
		if problem := tier.Problem(); problem != "" {
			return nil, fmt.Errorf("tier %q (tiers[%d]): %s", tier.Name, i, problem)
		}
		if seen[tier.Name] {
			return nil, fmt.Errorf("tier %q is named twice", tier.Name)
		}
		seen[tier.Name] = true
	}
	return &file, nil
}

// seedActorID is the updated_by of a tier row that a start wrote. A release adds its name after a space.
const seedActorID = "usage"

// seedActor is who a seeded tier is written by: the release that seeded it.
func seedActor(release string) Actor {
	if release == "" {
		return Actor{ID: seedActorID}
	}
	return Actor{ID: seedActorID + " " + release}
}

// seededBy reports whether a start wrote the row last. Only such a row is updated to the tier file.
func seededBy(actor string) bool {
	return actor == seedActorID || strings.HasPrefix(actor, seedActorID+" ")
}

// TierSync is what a start does with the tier file. A start adds the tiers that have no row and updates the rows it
// wrote itself. It keeps a row that someone changed through the management API, since a restart must not undo that
// change, and reports it instead.
type TierSync struct {
	// Added are the names of the tiers added.
	Added []string
	// Updated are the tiers updated to the tier file.
	Updated []TierChange
	// Kept are the tiers that differ from the tier file and were left as they are.
	Kept []TierChange
}

// TierChange is a tier whose row differs from the tier file.
type TierChange struct {
	Name string
	// Settings are the names of the settings that differ, such as fail_mode or limits.channels. They hold no values.
	Settings []string
	// UpdatedBy is who wrote the row last.
	UpdatedBy string
}

// tierWrite is a row the start writes: a new tier when before is nil, else an update of before.
type tierWrite struct {
	tier   usage.Tier
	before *Tier
}

// planTiers compares the tier file, which may be nil, with the rows. The built-in default tier counts only when
// neither has a default tier, so it never changes a row.
func planTiers(file *TierFile, rows []Tier) (TierSync, []tierWrite, error) {
	have := make(map[string]Tier, len(rows))
	for _, row := range rows {
		have[row.Name] = row
	}
	var tiers []usage.Tier
	if file != nil {
		tiers = file.Tiers
	}
	_, hasDefault := have[usage.DefaultTier]
	if !hasDefault && !slices.ContainsFunc(tiers, func(tier usage.Tier) bool { return tier.Name == usage.DefaultTier }) {
		tiers = slices.Concat(tiers, []usage.Tier{usage.BuiltInDefaultTier()})
	}
	var plan TierSync
	var writes []tierWrite
	for _, tier := range tiers {
		row, found := have[tier.Name]
		if !found {
			plan.Added = append(plan.Added, tier.Name)
			writes = append(writes, tierWrite{tier: tier})
			continue
		}
		settings, err := differingSettings(tier, row)
		if err != nil {
			return TierSync{}, nil, err
		}
		if len(settings) == 0 {
			continue
		}
		change := TierChange{Name: tier.Name, Settings: settings, UpdatedBy: row.UpdatedBy}
		if !seededBy(row.UpdatedBy) {
			plan.Kept = append(plan.Kept, change)
			continue
		}
		plan.Updated = append(plan.Updated, change)
		writes = append(writes, tierWrite{tier: tier, before: &row})
	}
	return plan, writes, nil
}

// differingSettings names the settings the row stores differently from the tier. It compares what SetTier would store,
// so the order of keys in the file never counts.
func differingSettings(tier usage.Tier, row Tier) ([]string, error) {
	var settings []string
	if tier.FailMode != row.FailMode {
		settings = append(settings, "fail_mode")
	}
	want, err := limitSettings(tier.Limits)
	if err != nil {
		return nil, err
	}
	have, err := limitSettings(row.Limits)
	if err != nil {
		return nil, err
	}
	names := slices.Collect(maps.Keys(want))
	for name := range have {
		if _, ok := want[name]; !ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		if !bytes.Equal(want[name], have[name]) {
			settings = append(settings, "limits."+name)
		}
	}
	return settings, nil
}

// limitSettings is each setting of the compacted limits as JSON, by name.
func limitSettings(limits usage.Limits) (map[string]json.RawMessage, error) {
	data, err := json.Marshal(limits.Compact())
	if err != nil {
		return nil, fmt.Errorf("ledger: compare tiers: %w", err)
	}
	var settings map[string]json.RawMessage
	if err := json.Unmarshal(data, &settings); err != nil {
		return nil, fmt.Errorf("ledger: compare tiers: %w", err)
	}
	return settings, nil
}

// SyncTiers brings the tier rows in line with the tier file, which may be nil, as planTiers decides: it adds the
// tiers with no row and updates the differing rows it wrote itself. Each write is audited as seeded by the release.
// Every replica syncs as it starts, one at a time.
func (l *Ledger) SyncTiers(ctx context.Context, file *TierFile, release string) (TierSync, error) {
	actor := seedActor(release)
	var plan TierSync
	err := l.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := lockTiers(ctx, tx); err != nil {
			return err
		}
		var rows []Tier
		if err := tx.NewSelect().Model(&rows).Scan(ctx); err != nil {
			return fmt.Errorf("ledger: sync tiers: %w", err)
		}
		var writes []tierWrite
		var err error
		if plan, writes, err = planTiers(file, rows); err != nil {
			return err
		}
		for _, write := range writes {
			row := Tier{Name: write.tier.Name, FailMode: write.tier.FailMode, Limits: write.tier.Limits.Compact(), UpdatedBy: actor.ID}
			if err := writeTier(ctx, tx, &row); err != nil {
				return fmt.Errorf("ledger: sync tiers: %s: %w", write.tier.Name, err)
			}
			var before any
			if write.before != nil {
				before = *write.before
			}
			if err := audit(ctx, tx, actor, "", ActionSeedTier, "", before, row); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return TierSync{}, err
	}
	return plan, nil
}

// PlanTierSync is what SyncTiers would do now, writing nothing.
func (l *Ledger) PlanTierSync(ctx context.Context, file *TierFile) (TierSync, error) {
	var rows []Tier
	if err := l.db.NewSelect().Model(&rows).Scan(ctx); err != nil {
		return TierSync{}, fmt.Errorf("ledger: plan tier sync: %w", err)
	}
	plan, _, err := planTiers(file, rows)
	return plan, err
}
