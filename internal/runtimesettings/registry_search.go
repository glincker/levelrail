package runtimesettings

import "time"

// Search ranking weights, read fresh on every query.
const (
	KeySearchWeightExact   = "search.weight_exact"
	KeySearchWeightPrefix  = "search.weight_prefix"
	KeySearchWeightWords   = "search.weight_words"
	KeySearchWeightText    = "search.weight_text"
	KeySearchWeightTypo    = "search.weight_typo"
	KeySearchUsageBoost    = "search.usage_boost_percent"
	KeySearchUsageHalfLife = "search.usage_half_life"
)

const searchWeightMax = 1000000

func init() {
	// ref: acda0108bab5
	for _, w := range []struct{ key, def, title, desc string }{
		{KeySearchWeightExact, "10000", "Search: exact name weight", "Rank weight of a hit whose name equals the query. Keep each search weight at least seven times the next lower one so better matches always come first."},
		{KeySearchWeightPrefix, "1000", "Search: name prefix weight", "Rank weight of a hit whose name starts with the query."},
		{KeySearchWeightWords, "100", "Search: whole word weight", "Rank weight of a hit whose name has a word starting with every query word."},
		{KeySearchWeightText, "10", "Search: text match weight", "Rank weight of a hit that contains the query anywhere, such as in an image name."},
		{KeySearchWeightTypo, "1", "Search: typo match weight", "Rank weight of a near miss."},
	} {
		registerLimitInt(w.key, "", w.def, w.title, w.desc+" From 1 to 1000000.", 1, searchWeightMax)
	}
	registerLimitInt(KeySearchUsageBoost, "", "50", "Search: usage boost", "The most a hit gains, in percent, from how often and how recently you opened it, from 0 to 500.", 0, 500)
	Register(Definition{
		Key: KeySearchUsageHalfLife, Category: CategoryObservability, Kind: KindDuration, Default: "336h", Apply: ApplyLive,
		CheckValue: durationRangeCheck(time.Hour, 8760*time.Hour),
		Title:      "Search: usage half-life", Description: "Time after which the boost from past use halves, from 1h to 8760h.",
	})
}
