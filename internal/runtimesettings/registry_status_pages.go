package runtimesettings

// KeyStatusPagesMax caps the extra status pages.
const KeyStatusPagesMax = "status_page.max_pages"

func init() {
	// ref: cae30006cfa5
	Register(Definition{
		Key: KeyStatusPagesMax, Category: CategoryObservability, Kind: KindInt, Default: "20", Env: "APP_STATUS_PAGES_MAX", Apply: ApplyLive,
		Title:       "Status pages",
		Description: "The most extra status pages that can be created besides the default one.",
	})
}
