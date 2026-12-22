package ledger

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/usage"
)

// TierPlanSuite compares tier files with tier rows, as a start and `usage tiers sync --dry-run` both do.
type TierPlanSuite struct {
	suite.Suite
}

func TestTierPlanSuite(t *testing.T) {
	suite.Run(t, new(TierPlanSuite))
}

func ptr[T any](v T) *T { return &v }

// plan is planTiers of the file's tiers and the rows, which must not fail.
func (s *TierPlanSuite) plan(file []usage.Tier, rows ...Tier) (TierSync, []tierWrite) {
	plan, writes, err := planTiers(&TierFile{Tiers: file}, rows)
	s.Require().NoError(err)
	return plan, writes
}

// row is the tier as a row last written by actor.
func row(tier usage.Tier, actor string) Tier {
	return Tier{Name: tier.Name, FailMode: tier.FailMode, Limits: tier.Limits.Compact(), UpdatedBy: actor}
}

var (
	defaultTier = usage.Tier{Name: usage.DefaultTier, FailMode: usage.FailClosed, Limits: usage.Limits{LowBalanceMicros: ptr(int64(10))}}
	tierA       = usage.Tier{Name: "tier-a", FailMode: usage.FailOpen, Limits: usage.Limits{
		SpendHardLimit: &usage.SpendHardLimit{DailyMicros: ptr(int64(30))},
		Channels:       map[string]usage.ChannelLimits{"sms": {PerDay: ptr(4), Countries: []string{"NL"}}, "voice": {Concurrent: ptr(2)}},
	}}
)

func (s *TierPlanSuite) TestTiersWithNoRowAreAddedInTheFilesOrder() {
	plan, writes := s.plan([]usage.Tier{tierA, defaultTier})

	s.Equal(TierSync{Added: []string{"tier-a", "default"}}, plan)
	s.Equal([]tierWrite{{tier: tierA}, {tier: defaultTier}}, writes)
}

func (s *TierPlanSuite) TestTheBuiltInDefaultIsAddedOnlyWhenNeitherTheFileNorTheDatabaseHasADefault() {
	plan, writes := s.plan([]usage.Tier{tierA})
	s.Equal(TierSync{Added: []string{"tier-a", "default"}}, plan)
	s.Equal([]tierWrite{{tier: tierA}, {tier: usage.BuiltInDefaultTier()}}, writes)

	noFile, writes, err := planTiers(nil, nil)
	s.Require().NoError(err)
	s.Equal(TierSync{Added: []string{"default"}}, noFile)
	s.Equal([]tierWrite{{tier: usage.BuiltInDefaultTier()}}, writes)

	seeded := row(defaultTier, "usage v1")
	plan, writes = s.plan([]usage.Tier{tierA}, seeded)
	s.Equal(TierSync{Added: []string{"tier-a"}}, plan, "a default row the file does not name stays as it is")
	s.Equal([]tierWrite{{tier: tierA}}, writes)

	noFile, writes, err = planTiers(nil, []Tier{seeded})
	s.Require().NoError(err)
	s.Equal(TierSync{}, noFile, "with no file the default row stays as it is")
	s.Empty(writes)
}

func (s *TierPlanSuite) TestARowEqualToTheFileIsNeitherWrittenNorReported() {
	// The file spells out settings that set nothing, which SetTier compacts away before it stores them.
	spelled := tierA
	spelled.Limits.Sandbox = &usage.SandboxLimits{}
	spelled.Limits.AllowedModels = []string{}
	spelled.Limits.Channels = map[string]usage.ChannelLimits{"sms": {PerDay: ptr(4), Countries: []string{"NL"}}, "voice": {Concurrent: ptr(2)}, "rcs": {}}

	plan, writes := s.plan([]usage.Tier{spelled, defaultTier}, row(tierA, "usage v1"), row(defaultTier, "staff-1"))

	s.Equal(TierSync{}, plan)
	s.Empty(writes)
}

func (s *TierPlanSuite) TestADifferingRowTheStartWroteIsUpdatedToTheFile() {
	old := row(tierA, "usage v1")
	changed := tierA
	changed.FailMode = usage.FailClosed
	changed.Limits.LowBalanceMicros = ptr(int64(5))
	unversioned := row(defaultTier, "usage")
	newDefault := defaultTier
	newDefault.Limits.LowBalanceMicros = ptr(int64(11))

	plan, writes := s.plan([]usage.Tier{changed, newDefault}, old, unversioned)

	s.Equal(TierSync{Updated: []TierChange{
		{Name: "tier-a", Settings: []string{"fail_mode", "limits.low_balance_micros"}, UpdatedBy: "usage v1"},
		{Name: "default", Settings: []string{"limits.low_balance_micros"}, UpdatedBy: "usage"},
	}}, plan)
	s.Equal([]tierWrite{{tier: changed, before: &old}, {tier: newDefault, before: &unversioned}}, writes)
}

func (s *TierPlanSuite) TestADifferingRowSomeoneElseWroteIsKeptAndReported() {
	changed := tierA
	changed.FailMode = usage.FailClosed
	newDefault := defaultTier
	newDefault.Limits.LowBalanceMicros = ptr(int64(11))
	other := usage.Tier{Name: "tier-b", FailMode: usage.FailOpen}
	newOther := usage.Tier{Name: "tier-b", FailMode: usage.FailClosed}

	plan, writes := s.plan([]usage.Tier{changed, newDefault, newOther},
		row(tierA, "staff-1"), row(defaultTier, "usage-bot"), row(other, "usagev1"))

	s.Equal(TierSync{Kept: []TierChange{
		{Name: "tier-a", Settings: []string{"fail_mode"}, UpdatedBy: "staff-1"},
		{Name: "default", Settings: []string{"limits.low_balance_micros"}, UpdatedBy: "usage-bot"},
		{Name: "tier-b", Settings: []string{"fail_mode"}, UpdatedBy: "usagev1"},
	}}, plan, "only usage, or usage and a space, is the start")
	s.Empty(writes)
}

func (s *TierPlanSuite) TestTheReportNamesEachDifferingSettingAndNoValue() {
	// A setting only the file has, one only the row has, and one both have with another value.
	file := usage.Tier{Name: "tier-a", FailMode: usage.FailOpen, Limits: usage.Limits{
		Sandbox:        &usage.SandboxLimits{MaxCPU: ptr(2)},
		Channels:       map[string]usage.ChannelLimits{"sms": {PerDay: ptr(5)}},
		AllowedModels:  []string{"openai/model-a"},
		SpendHardLimit: &usage.SpendHardLimit{DailyMicros: ptr(int64(30))},
	}}
	stored := usage.Tier{Name: "tier-a", FailMode: usage.FailOpen, Limits: usage.Limits{
		Channels:             map[string]usage.ChannelLimits{"sms": {PerDay: ptr(4)}},
		MaxRequestCostMicros: ptr(int64(7)),
		SpendHardLimit:       &usage.SpendHardLimit{DailyMicros: ptr(int64(30))},
	}}

	plan, _ := s.plan([]usage.Tier{file, defaultTier}, row(stored, "staff-1"), row(defaultTier, "staff-1"))

	s.Equal(TierSync{Kept: []TierChange{{Name: "tier-a", UpdatedBy: "staff-1", Settings: []string{
		"limits.allowed_models", "limits.channels", "limits.max_request_cost_micros", "limits.sandbox",
	}}}}, plan)
}

func (s *TierPlanSuite) TestAZeroLimitDiffersFromNoLimit() {
	// The file's form is what the row then stores; the start does not decide that 0 and nothing mean the same.
	zero := tierA
	zero.Limits.MaxRequestCostMicros = ptr(int64(0))

	plan, _ := s.plan([]usage.Tier{zero, defaultTier}, row(tierA, "usage v1"), row(defaultTier, "usage v1"))

	s.Equal(TierSync{Updated: []TierChange{{Name: "tier-a", Settings: []string{"limits.max_request_cost_micros"}, UpdatedBy: "usage v1"}}}, plan)
}
