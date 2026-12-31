package pricing

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type CostCardSuite struct {
	suite.Suite
}

func TestCostCardSuite(t *testing.T) {
	suite.Run(t, new(CostCardSuite))
}

func (s *CostCardSuite) TestPairedUSFixtureKeepsCustomerSellPriceFixedWhileVendorCostDiffersByCard() {
	// Customer sell catalog: $2.00/1M input tokens * 1.08x = $2.16/1M -> 2160 micros for 1000k tokens.
	sellEntries := []Entry{
		Priced(Entry{
			Modality: "llm",
			Provider: "openai",
			Model:    "gpt-5-mini",
			Region:   RegionUS,
			Rates: map[Meter]Rate{
				InputTokens: {USD: 2.00, Per: 1_000_000},
			},
		}),
	}
	sellList, err := NewList("sell-v1", sellEntries, nil)
	s.Require().NoError(err)

	// Private operator Cost Cards: general US = $2.00/1M (2000 micros), HIPAA US = $2.20/1M (2200 micros).
	costList, err := NewCostList("cost-v1", []CostCardEntry{
		{
			CostCard: "openai_us_general",
			Modality: "llm",
			Provider: "openai",
			Model:    "gpt-5-mini",
			Region:   RegionUS,
			Rates: map[Meter]Rate{
				InputTokens: {USD: 2.00, Per: 1_000_000},
			},
		},
		{
			CostCard: "openai_us_hipaa",
			Modality: "llm",
			Provider: "openai",
			Model:    "gpt-5-mini",
			Region:   RegionUS,
			Rates: map[Meter]Rate{
				InputTokens: {USD: 2.20, Per: 1_000_000},
			},
		},
	}, nil)
	s.Require().NoError(err)

	used := Quantities{InputTokens: 1_000} // 1,000 tokens -> 2.16 -> wait: 1M * 1e-6 = 1 dollar = 1e6 micros!
	// 1,000,000 tokens at $2.00/1M = $2.00 = 2_000_000 micros; 1,000 tokens = 2,000 micros!
	sellQuote := sellList.Quote(Item{Modality: "llm", Provider: "openai", Model: "gpt-5-mini", Region: RegionUS}, used)
	s.Equal(int64(2160), sellQuote.CostMicros)

	genCost := costList.QuoteCost(CostItem{CostCard: "openai_us_general", Modality: "llm", Provider: "openai", Model: "gpt-5-mini", Region: RegionUS}, used)
	s.True(genCost.Matched)
	s.Equal(int64(2000), genCost.VendorCostMicros)
	s.Equal("cost-v1", genCost.Version)

	hipaaCost := costList.QuoteCost(CostItem{CostCard: "openai_us_hipaa", Modality: "llm", Provider: "openai", Model: "gpt-5-mini", Region: RegionUS}, used)
	s.True(hipaaCost.Matched)
	s.Equal(int64(2200), hipaaCost.VendorCostMicros)
	s.Equal("cost-v1", hipaaCost.Version)

	// Re-checking sell quote confirms private cost cards never mutate customer prices.
	s.Equal(int64(2160), sellList.Quote(Item{Modality: "llm", Provider: "openai", Model: "gpt-5-mini", Region: RegionUS}, used).CostMicros)
}

func (s *CostCardSuite) TestWithdrawnCostCardDoesNotUseStaleRates() {
	costList, err := NewCostList("cost-v2", []CostCardEntry{
		{
			CostCard:  "openai_us_hipaa",
			Modality:  "llm",
			Provider:  "openai",
			Model:     "gpt-5-mini",
			Region:    RegionUS,
			Withdrawn: true,
			Version:   "withdraw-1",
		},
	}, nil)
	s.Require().NoError(err)

	item := CostItem{CostCard: "openai_us_hipaa", Modality: "llm", Provider: "openai", Model: "gpt-5-mini", Region: RegionUS}
	s.False(costList.CoversCost(item))
	q := costList.QuoteCost(item, Quantities{InputTokens: 1_000})
	s.True(q.Withdrawn)
	s.False(q.Matched)
	s.Equal(int64(0), q.VendorCostMicros)
	s.Equal("withdraw-1", q.Version)
}

func (s *CostCardSuite) TestActiveCostListPinnedSnapshotSurvivesMidStreamReload() {
	v1, err := NewCostList("cost-v1", []CostCardEntry{
		{
			CostCard: "openai_us_hipaa",
			Modality: "llm",
			Provider: "openai",
			Model:    "gpt-5-mini",
			Region:   RegionUS,
			Rates:    map[Meter]Rate{InputTokens: {USD: 2.20, Per: 1_000_000}},
		},
	}, nil)
	s.Require().NoError(err)

	v2, err := NewCostList("cost-v2", []CostCardEntry{
		{
			CostCard: "openai_us_hipaa",
			Modality: "llm",
			Provider: "openai",
			Model:    "gpt-5-mini",
			Region:   RegionUS,
			Rates:    map[Meter]Rate{InputTokens: {USD: 3.00, Per: 1_000_000}},
		},
	}, nil)
	s.Require().NoError(err)

	active := NewActiveCostList(v1)
	pinned := active.Snapshot()
	active.Swap(v2)

	item := CostItem{CostCard: "openai_us_hipaa", Modality: "llm", Provider: "openai", Model: "gpt-5-mini", Region: RegionUS}
	s.Equal(int64(2200), pinned.QuoteCost(item, Quantities{InputTokens: 1_000}).VendorCostMicros)
	s.Equal(int64(3000), active.QuoteCost(item, Quantities{InputTokens: 1_000}).VendorCostMicros)
}
