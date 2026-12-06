package runtimesettings

// Fleet package search bounds.
const (
	KeySCSearchMaxResults      = "supply_chain.search_max_results"
	KeySCSearchBackfill        = "supply_chain.search_backfill_per_query"
	KeySCSearchIndexMaxEntries = "supply_chain.search_index_max_entries"
	KeySCSearchIndexKeep       = "supply_chain.search_index_keep_per_app"
)

func init() {
	// ref: 39f3eabd41be
	Register(Definition{
		Key: KeySCSearchMaxResults, Category: CategorySecurity, Kind: KindInt, Default: "200",
		Env: "APP_SUPPLYCHAIN_SEARCH_MAX_RESULTS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 2000),
		Title:       "Package search result cap",
		Description: "Most matches, and most apps listed as not searched, that one package or advisory search returns.",
	})
	Register(Definition{
		Key: KeySCSearchBackfill, Category: CategorySecurity, Kind: KindInt, Default: "25",
		Env: "APP_SUPPLYCHAIN_SEARCH_BACKFILL_PER_QUERY", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 500),
		Title:       "SBOMs indexed per search",
		Description: "Most stored SBOM documents one search reads to index releases that are not indexed yet. The rest are reported as pending.",
	})
	Register(Definition{
		Key: KeySCSearchIndexMaxEntries, Category: CategorySecurity, Kind: KindInt, Default: "20000",
		Env: "APP_SUPPLYCHAIN_SEARCH_INDEX_MAX_ENTRIES", Apply: ApplyLive,
		CheckValue:  intRangeCheck(100, 200000),
		Title:       "Search index entries per release",
		Description: "Most packages, and most findings, indexed for one release. A release over the cap is reported as partially searched.",
	})
	Register(Definition{
		Key: KeySCSearchIndexKeep, Category: CategorySecurity, Kind: KindInt, Default: "3",
		Env: "APP_SUPPLYCHAIN_SEARCH_INDEX_KEEP_PER_APP", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 50),
		Title:       "Indexed releases per app",
		Description: "Releases of each app kept in the search index. The serving release is always kept.",
	})
}
