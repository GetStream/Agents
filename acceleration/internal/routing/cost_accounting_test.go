package routing

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/pricing"
)

type CostAccountingSuite struct {
	suite.Suite
}

func TestCostAccountingSuite(t *testing.T) {
	suite.Run(t, new(CostAccountingSuite))
}

func (s *CostAccountingSuite) TestPairedUSFixtureRecordsIdenticalCustomerChargeAndDistinctVendorCostsAndAbsorbedRetry() {
	// Customer sell catalog: $2.00/1M input * 1.08 = $2.16/1M -> 2160 micros per 1,000 tokens.
	sellList, err := pricing.NewList("sell-v1", []pricing.Entry{
		pricing.Priced(pricing.Entry{
			Modality: string(LLM),
			Provider: "openai",
			Model:    "gpt-5-mini",
			Region:   pricing.RegionUS,
			Rates:    map[pricing.Meter]pricing.Rate{pricing.InputTokens: {USD: 2.00, Per: 1_000_000}},
		}),
		pricing.Priced(pricing.Entry{
			Modality: string(LLM),
			Provider: "openai",
			Model:    "gpt-5-mini",
			Region:   pricing.RegionUS,
			BYOK:     true,
			Rates:    map[pricing.Meter]pricing.Rate{pricing.InputTokens: {USD: 2.00, Per: 1_000_000}},
		}),
	}, nil)
	s.Require().NoError(err)

	// Private Cost Cards:
	// - openai_us_general: $2.00/1M (2000 micros per 1,000 tokens)
	// - openai_us_hipaa:   $2.20/1M (2200 micros per 1,000 tokens; 4000 tokens at $0.11/1M = 440, or at $2.20/1M = 8800)
	// - openai_us_hipaa_retry: $0.11/1M -> 4000 tokens = 440 micros (matches exact 440 absorbed retry example)
	costList, err := pricing.NewCostList("cc-v1", []pricing.CostCardEntry{
		{
			CostCard: "openai_us_general",
			Modality: string(LLM),
			Provider: "openai",
			Model:    "gpt-5-mini",
			Region:   pricing.RegionUS,
			Rates:    map[pricing.Meter]pricing.Rate{pricing.InputTokens: {USD: 2.00, Per: 1_000_000}},
		},
		{
			CostCard: "openai_us_hipaa",
			Modality: string(LLM),
			Provider: "openai",
			Model:    "gpt-5-mini",
			Region:   pricing.RegionUS,
			Rates:    map[pricing.Meter]pricing.Rate{pricing.InputTokens: {USD: 2.20, Per: 1_000_000}},
		},
		{
			CostCard: "openai_us_hipaa_fast",
			Modality: string(LLM),
			Provider: "openai",
			Model:    "gpt-5-mini",
			Region:   pricing.RegionUS,
			Rates:    map[pricing.Meter]pricing.Rate{pricing.InputTokens: {USD: 0.11, Per: 1_000_000}},
		},
	}, nil)
	s.Require().NoError(err)

	recorder := newRecorder(LLM, nil, nil, nil, nil, sellList, nil)
	recorder.SetCostPricer(costList)

	generalCfg := ProviderConfig{
		Provider: "openai",
		Model:    "gpt-5-mini",
		Region:   pricing.RegionUS,
		Binding: Binding{
			ID:                "bnd_gen_us",
			Revision:          "rev_1",
			AccountID:         "openai_general_us",
			Processor:         "openai",
			InvoiceAccountRef: "inv_openai_general_us",
			CostCard:          "openai_us_general",
			CostRegion:        pricing.RegionUS,
			Operation:         "llm.generate",
			Explicit:          true,
		},
	}
	hipaaCfg := ProviderConfig{
		Provider: "openai",
		Model:    "gpt-5-mini",
		Region:   pricing.RegionUS,
		BAA:      true,
		Binding: Binding{
			ID:                "bnd_hipaa_us",
			Revision:          "rev_1",
			AccountID:         "openai_hipaa_us",
			Processor:         "openai",
			InvoiceAccountRef: "inv_openai_hipaa_us",
			CostCard:          "openai_us_hipaa",
			CostRegion:        pricing.RegionUS,
			Operation:         "llm.generate",
			Explicit:          true,
		},
	}

	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)

	// 1. General US billable request: customer charge 2160, vendor cost 2000.
	genRow, _ := recorder.price(generalCfg, Stat{
		Owner:         Owner{CustomerID: "app-1", Attribution: Attribution{OrganizationID: "org-1"}, Tags: Tags{"env": "prod"}},
		UsageID:       uuid.New(),
		StartedAt:     now,
		Usage:         Usage{InputTokens: 1_000},
		LogicalWorkID: "work-1",
		AttemptID:     "att-1",
		Success:       true,
	})
	s.Equal(int64(2160), genRow.CostMicros)
	s.Equal(int64(2000), genRow.BaseCostMicros)
	s.True(genRow.Billable)
	s.Equal("bnd_gen_us", genRow.BindingID)
	s.Equal("inv_openai_general_us", genRow.InvoiceAccountRef)
	s.Equal("openai_us_general", genRow.CostCard)
	s.Equal("cc-v1", genRow.CostVersion)
	s.Equal("work-1", genRow.LogicalWorkID)
	s.Equal("att-1", genRow.AttemptID)
	// Internal attribution must never leak into customer Tags.
	s.Equal(map[string]string{"env": "prod"}, genRow.Tags)

	// 2. HIPAA US billable request: SAME customer charge 2160, HIGHER vendor cost 2200.
	hipaaRow, _ := recorder.price(hipaaCfg, Stat{
		Owner:         Owner{CustomerID: "app-2", Attribution: Attribution{OrganizationID: "org-2", HIPAA: true}},
		UsageID:       uuid.New(),
		StartedAt:     now,
		Usage:         Usage{InputTokens: 1_000},
		LogicalWorkID: "work-2",
		AttemptID:     "att-1",
		Success:       true,
	})
	s.Equal(int64(2160), hipaaRow.CostMicros)
	s.Equal(int64(2200), hipaaRow.BaseCostMicros)
	s.True(hipaaRow.Billable)
	s.Equal("bnd_hipaa_us", hipaaRow.BindingID)
	s.Equal("inv_openai_hipaa_us", hipaaRow.InvoiceAccountRef)
	s.Equal("openai_us_hipaa", hipaaRow.CostCard)
	s.Equal("cc-v1", hipaaRow.CostVersion)

	// 3. Absorbed 4000-token retry (Free: true): 0 customer charge, 440 vendor cost preserved!
	retryCfg := hipaaCfg
	retryCfg.Binding.CostCard = "openai_us_hipaa_fast"
	retryRow, _ := recorder.price(retryCfg, Stat{
		Owner:         Owner{CustomerID: "app-2", Attribution: Attribution{OrganizationID: "org-2", HIPAA: true}},
		UsageID:       uuid.New(),
		StartedAt:     now,
		Usage:         Usage{InputTokens: 4_000},
		Free:          true,
		LogicalWorkID: "work-2",
		AttemptID:     "att-retry-1",
		Success:       false,
	})
	s.Equal(int64(0), retryRow.CostMicros)
	s.False(retryRow.Billable)
	s.Equal(int64(440), retryRow.BaseCostMicros)

	// 4. CostElsewhere zeroes vendor cost so another row carrying the cost is not double-counted.
	elsewhereRow, _ := recorder.price(hipaaCfg, Stat{
		Owner:         Owner{CustomerID: "app-2", Attribution: Attribution{OrganizationID: "org-2"}},
		UsageID:       uuid.New(),
		StartedAt:     now,
		Usage:         Usage{InputTokens: 1_000},
		Free:          true,
		CostElsewhere: true,
	})
	s.Equal(int64(0), elsewhereRow.CostMicros)
	s.Equal(int64(0), elsewhereRow.BaseCostMicros)

	// 5. BYOK charges customer BYOK fee (20% of $2.00 = 400 micros) and records 0 managed vendor cost.
	byokCfg := hipaaCfg
	byokCfg.BYOK = true
	byokRow, _ := recorder.price(byokCfg, Stat{
		Owner:     Owner{CustomerID: "app-byok", Attribution: Attribution{OrganizationID: "org-3"}},
		UsageID:   uuid.New(),
		StartedAt: now,
		Usage:     Usage{InputTokens: 1_000},
		Success:   true,
	})
	s.Equal(int64(400), byokRow.CostMicros)
	s.Equal(int64(0), byokRow.BaseCostMicros)
	s.Empty(byokRow.CostCard)
	s.Empty(byokRow.InvoiceAccountRef)
	s.Empty(byokRow.BindingID)

	// 6. Shipped usage.Event carries all attribution fields without altering UsageID.
	ev := eventOf(hipaaRow, "router/us/pod-1")
	s.Equal(hipaaRow.UsageID, ev.UsageID)
	s.Equal("bnd_hipaa_us", ev.BindingID)
	s.Equal("rev_1", ev.BindingRevision)
	s.Equal("openai", ev.Processor)
	s.Equal("inv_openai_hipaa_us", ev.InvoiceAccountRef)
	s.Equal("openai_us_hipaa", ev.CostCard)
	s.Equal("cc-v1", ev.CostVersion)
	s.Equal(pricing.RegionUS, ev.CostRegion)
	s.Equal("llm.generate", ev.Operation)
	s.Equal("work-2", ev.LogicalWorkID)
	s.Equal("att-1", ev.AttemptID)
}
