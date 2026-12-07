package store

import (
	"errors"
	"testing"

	"github.com/GetStream/Vision-Agents/acceleration/internal/pricing"
	"github.com/stretchr/testify/require"
)

func TestPriceEntryValidate(t *testing.T) {
	rates := map[pricing.Meter]pricing.Rate{pricing.InputTokens: {USD: 1, Per: 1_000_000}}
	valid := func() PriceEntry {
		return PriceEntry{Change: "2027-01", SKU: "llm/gpt", Region: "global", Rates: rates, Prices: rates}
	}
	entry := valid()
	require.NoError(t, entry.Validate())
	for name, unpriced := range map[string]PriceEntry{
		"free":      {Change: "2027-01", SKU: "llm/gpt", Region: "global", Rates: rates, Free: true},
		"withdrawn": {Change: "2027-01", SKU: "llm/gpt", Region: "global", Rates: rates, Withdrawn: true},
		"no rates":  {Change: "2027-01", SKU: "llm/gpt", Region: "global"},
	} {
		require.NoError(t, unpriced.Validate(), name)
	}

	for field, broken := range map[string]func(*PriceEntry){
		"change": func(e *PriceEntry) { e.Change = "" },
		"sku":    func(e *PriceEntry) { e.SKU = "" },
		"region": func(e *PriceEntry) { e.Region = "" },
		"prices": func(e *PriceEntry) { e.Prices = nil },
	} {
		entry := valid()
		broken(&entry)
		var invalid *ValidationError
		require.True(t, errors.As(entry.Validate(), &invalid), field)
		require.Equal(t, field, invalid.Field)
	}
}

// An insert scans the columns it returns back into the row, so a row that shared the entry's
// maps would write into the vendor list every price list of the process reads.
func TestAPriceEntryRowSharesNothingWithItsEntry(t *testing.T) {
	rates := func(usd float64) map[pricing.Meter]pricing.Rate {
		return map[pricing.Meter]pricing.Rate{pricing.InputTokens: {USD: usd, Per: 1_000_000}}
	}
	entry := func() pricing.Entry {
		return pricing.Entry{Modality: "llm", Provider: "openai", Model: "m", Region: pricing.RegionUS,
			When: map[string]string{"service_tier": "flex"}, Rates: rates(1), Prices: rates(2),
			Tiers:      []pricing.Tier{{AboveInputTokens: 1_000, Rates: rates(3)}},
			PriceTiers: []pricing.Tier{{AboveInputTokens: 1_000, Rates: rates(4)}}}
	}
	given := entry()
	row := priceEntryOf("2027-01", given)

	row.Attributes["service_tier"] = "priority"
	row.Rates[pricing.InputTokens] = pricing.Rate{USD: 100, Per: 1}
	row.Prices[pricing.InputTokens] = pricing.Rate{USD: 100, Per: 1}
	row.Tiers[0].Rates[pricing.InputTokens] = pricing.Rate{USD: 100, Per: 1}
	row.Tiers[0].AboveInputTokens = 1
	row.PriceTiers[0].Rates[pricing.InputTokens] = pricing.Rate{USD: 100, Per: 1}
	row.PriceTiers[0].AboveInputTokens = 1

	require.Equal(t, entry(), given)
}
