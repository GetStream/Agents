package routing

import (
	"log/slog"
	"maps"
	"slices"
	"sync"

	"github.com/GetStream/Vision-Agents/acceleration/internal/pricing"
	"github.com/GetStream/Vision-Agents/acceleration/prices"
)

var (
	embeddedPricesOnce sync.Once
	embeddedPricesList *pricing.List
	embeddedPricesErr  error
)

// Prices is the price list for work on the config's providers when nobody passed one: the
// rates the config sets itself, charged as they are written, then the vendor list embedded in
// the binary, priced as a first load prices it, with the providers it marks local. A router
// passes the list it was given instead.
func Prices(config Config, logger *slog.Logger) (*pricing.List, error) {
	var own []pricing.Entry
	for _, entry := range PriceEntries(config) {
		if entry.Free || len(entry.Rates) > 0 || len(entry.Tiers) > 0 {
			entry.Local = false
			entry.Version = "config"
			own = append(own, pricing.AtCost(entry))
		}
	}
	local := LocalItems(config)
	if len(own) == 0 && len(local) == 0 {
		embeddedPricesOnce.Do(func() {
			embeddedPricesList, embeddedPricesErr = pricing.NewList(
				prices.EmbeddedVersion(""),
				prices.Vendor().Entries,
				slog.New(slog.DiscardHandler),
			)
		})
		if embeddedPricesErr != nil {
			return nil, embeddedPricesErr
		}
		return embeddedPricesList.WithLogger(logger), nil
	}
	entries := prices.Merge(prices.File{Entries: own}, prices.Vendor())
	return pricing.NewList(prices.EmbeddedVersion(""), prices.WithLocal(entries, local), logger)
}

// PriceEntries is the price list the config's price: blocks declare, at the vendors' rates:
// one entry per provider in every modality, in the provider's region, and one more for each
// service tier a provider names.
func PriceEntries(config Config) []pricing.Entry {
	var entries []pricing.Entry
	for _, modality := range slices.Sorted(maps.Keys(config)) {
		for _, provider := range config[modality].Providers {
			entry := entryOf(modality, provider)
			entries = append(entries, entry)
			tiers := provider.Price.ServiceTiers
			for _, tier := range slices.Sorted(maps.Keys(tiers)) {
				entries = append(entries, atServiceTier(entry, tier, tiers[tier]))
			}
		}
	}
	return entries
}

// entryOf is a provider's default entry. A rate of zero is left out, so it falls back to
// the rate it would fall back to rather than pricing at nothing.
func entryOf(modality Modality, config ProviderConfig) pricing.Entry {
	price := config.Price
	rates := map[pricing.Meter]pricing.Rate{}
	rate := func(meter pricing.Meter, usd float64, per int64) {
		if usd != 0 {
			rates[meter] = pricing.Rate{USD: usd, Per: per}
		}
	}
	rate(pricing.Characters, price.PerMillionChars, 1_000_000)
	rate(pricing.AudioMs, price.PerAudioHour, 3_600_000)
	rate(pricing.InputTokens, price.PerMillionInputTokens, 1_000_000)
	rate(pricing.CachedInputTokens, price.PerMillionCachedInputTokens, 1_000_000)
	rate(pricing.CacheWriteInputTokens, price.PerMillionCacheWriteInputTokens, 1_000_000)
	rate(pricing.OutputTokens, price.PerMillionOutputTokens, 1_000_000)
	rate(pricing.Requests, price.PerThousandRequests, 1_000)
	rate(pricing.Images, price.PerImage, 1)
	rate(pricing.Pixels, price.PerMegapixel, 1_000_000)
	maps.Copy(rates, price.Rates)

	entry := pricing.Entry{
		Modality: string(modality),
		Provider: config.Provider,
		Model:    config.Model,
		Region:   regionOf(config),
		BYOK:     config.BYOK,
		Free:     price.Free,
		Local:    config.Local,
	}
	if len(rates) > 0 {
		entry.Rates = rates
	}
	for _, tier := range price.ContextTiers {
		entry.Tiers = append(entry.Tiers, pricing.Tier{
			AboveInputTokens: tier.AboveInputTokens,
			Rates:            atContextTier(rates, tier),
		})
	}
	return entry
}

// atContextTier is the rates multiplied as the tier says: input and output by their own
// factors, anything else as it is.
func atContextTier(rates map[pricing.Meter]pricing.Rate, tier ContextTier) map[pricing.Meter]pricing.Rate {
	scaled := make(map[pricing.Meter]pricing.Rate, len(rates))
	for meter, rate := range rates {
		switch {
		case tier.Input != 0 && slices.Contains(pricing.InputMeters, meter):
			rate.USD *= tier.Input
		case tier.Output != 0 && slices.Contains(pricing.OutputMeters, meter):
			rate.USD *= tier.Output
		}
		scaled[meter] = rate
	}
	return scaled
}

// atServiceTier is the entry for work the vendor served at that tier: every rate, its
// context tiers' included, times the factor.
func atServiceTier(entry pricing.Entry, tier string, factor float64) pricing.Entry {
	scale := func(rates map[pricing.Meter]pricing.Rate) map[pricing.Meter]pricing.Rate {
		if rates == nil {
			return nil
		}
		scaled := make(map[pricing.Meter]pricing.Rate, len(rates))
		for meter, rate := range rates {
			rate.USD *= factor
			scaled[meter] = rate
		}
		return scaled
	}
	tiered := entry
	tiered.When = map[string]string{"service_tier": tier}
	tiered.Rates = scale(entry.Rates)
	tiered.Tiers = nil
	for _, long := range entry.Tiers {
		tiered.Tiers = append(tiered.Tiers, pricing.Tier{AboveInputTokens: long.AboveInputTokens, Rates: scale(long.Rates)})
	}
	return tiered
}

// ItemOf is what work on a provider of a modality is priced as: in the provider's region, and
// BYOK when the provider was built with the customer's own key.
func ItemOf(modality Modality, config ProviderConfig, attributes map[string]string) pricing.Item {
	return pricing.Item{Modality: string(modality), Provider: config.Provider, Model: config.Model,
		Region: regionOf(config), BYOK: config.BYOK, Attributes: attributes}
}

// regionOf is the region a provider's work runs in. A config built in code, as metering builds
// one for phone, knowledge, memory or sandbox work, names none and runs in the default.
func regionOf(config ProviderConfig) string {
	if config.Region == "" {
		return pricing.DefaultRegion
	}
	return config.Region
}

type itemIdentity struct {
	Modality string
	Provider string
	Model    string
	Region   string
	BYOK     bool
}

func itemIdentityOf(item pricing.Item) itemIdentity {
	return itemIdentity{
		Modality: item.Modality,
		Provider: item.Provider,
		Model:    item.Model,
		Region:   item.Region,
		BYOK:     item.BYOK,
	}
}

// Items is one item, with no attributes, per logical provider model in every modality and
// region: what a deployment checks for work it would bill with no price. Multiple serving
// profiles of the same model in one region share one customer sell item.
func Items(config Config) []pricing.Item {
	var items []pricing.Item
	seen := map[itemIdentity]struct{}{}
	for _, modality := range slices.Sorted(maps.Keys(config)) {
		for _, provider := range config[modality].Providers {
			item := ItemOf(modality, provider, nil)
			key := itemIdentityOf(item)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			items = append(items, item)
		}
	}
	return items
}

// LocalItems is the items whose provider this deployment runs itself.
func LocalItems(config Config) []pricing.Item {
	var items []pricing.Item
	seen := map[itemIdentity]struct{}{}
	for _, modality := range slices.Sorted(maps.Keys(config)) {
		for _, provider := range config[modality].Providers {
			if provider.Local {
				item := ItemOf(modality, provider, nil)
				key := itemIdentityOf(item)
				if _, ok := seen[key]; ok {
					continue
				}
				seen[key] = struct{}{}
				items = append(items, item)
			}
		}
	}
	return items
}

// CostItemOf returns the private operator CostItem for a concrete compiled binding, or a
// zero CostItem for BYOK or bindings that name no cost_card.
func CostItemOf(modality Modality, config ProviderConfig, attributes map[string]string) pricing.CostItem {
	if config.BYOK || config.Binding.CostCard == "" {
		return pricing.CostItem{}
	}
	region := config.Binding.CostRegion
	if region == "" {
		region = regionOf(config)
	}
	return pricing.CostItem{
		CostCard:   config.Binding.CostCard,
		Modality:   string(modality),
		Provider:   config.Provider,
		Model:      config.Model,
		Region:     region,
		Attributes: attributes,
	}
}

// CostItems returns every unique private CostItem required by explicit bindings in config.
func CostItems(config Config) []pricing.CostItem {
	type key struct{ costCard, modality, provider, model, region string }
	seen := map[key]struct{}{}
	var items []pricing.CostItem
	for _, modality := range slices.Sorted(maps.Keys(config)) {
		for _, provider := range config[modality].Providers {
			item := CostItemOf(modality, provider, nil)
			if item.CostCard == "" {
				continue
			}
			k := key{item.CostCard, item.Modality, item.Provider, item.Model, item.Region}
			if _, ok := seen[k]; ok {
				continue
			}
			seen[k] = struct{}{}
			items = append(items, item)
		}
	}
	return items
}

// quote prices what one unit of work used. A customer's own model carries its price in its
// config: its name is the customer's, so no list shared by every customer can hold it. Its
// cost is what the customer's host bills them, so it is shown at those rates but counts toward
// no spend, and a model with no rate is free rather than unpriced.
func quote(pricer pricing.Pricer, modality Modality, config ProviderConfig, attributes map[string]string, used pricing.Quantities) pricing.Quote {
	if config.Provider == CustomProvider {
		own := pricing.AtCost(entryOf(modality, config)).Quote(used)
		own.Billable, own.Unpriced = false, false
		return own
	}
	return pricer.Quote(ItemOf(modality, config, attributes), used)
}

// quoteBesideQuoted is quote for work whose cost the vendor quoted outright, such as a number's
// monthly charge: the amount the vendor quoted is its price, so an item with no entry is not
// logged as billable work with no price.
func quoteBesideQuoted(pricer pricing.Pricer, modality Modality, config ProviderConfig, attributes map[string]string, used pricing.Quantities) pricing.Quote {
	if config.Provider == CustomProvider {
		return quote(pricer, modality, config, attributes, used)
	}
	item := ItemOf(modality, config, attributes)
	entry, ok := pricer.Entry(item)
	if !ok {
		entry = pricing.Entry{Modality: item.Modality, Provider: item.Provider, Model: item.Model, Region: item.Region, BYOK: item.BYOK}
	}
	return entry.Quote(used)
}
