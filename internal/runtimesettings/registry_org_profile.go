package runtimesettings

import "time"

// Organization profile keys.
const (
	KeyOrgsAvatarMaxBytes     = "orgs.avatar_max_bytes"
	KeyOrgsAvatarMaxDimension = "orgs.avatar_max_dimension"
	KeyOrgsBannerMaxBytes     = "orgs.banner_max_bytes"
	KeyOrgsBannerMaxDimension = "orgs.banner_max_dimension"
	KeyAccountAvatarMaxBytes  = "account.avatar_max_bytes"
	KeyAccountAvatarMaxDim    = "account.avatar_max_dimension"
	KeyProfileGravatarEnabled = "profile.gravatar_enabled"
	KeyProfileGravatarTTL     = "profile.gravatar_cache_ttl"
	KeyProfileGravatarMax     = "profile.gravatar_cache_max"
	KeyProfileImageURLImport  = "profile.image_url_import_enabled"
)

func init() {
	Register(Definition{
		Key: KeyOrgsAvatarMaxBytes, Category: CategorySecurity, Kind: KindInt, Default: "262144",
		Env: "APP_ORGS_AVATAR_MAX_BYTES", Apply: ApplyLive, CheckValue: intRangeCheck(16384, 2097152),
		Title:       "Organization avatar: largest upload",
		Description: "Most bytes an organization avatar upload may have, from 16384 to 2097152. The next upload uses a changed value.",
	})
	Register(Definition{
		Key: KeyOrgsAvatarMaxDimension, Category: CategorySecurity, Kind: KindInt, Default: "1024",
		Env: "APP_ORGS_AVATAR_MAX_DIMENSION", Apply: ApplyLive, CheckValue: intRangeCheck(64, 4096),
		Title:       "Organization avatar: largest side in pixels",
		Description: "Widest or tallest an organization avatar may be, from 64 to 4096 pixels. Checked from the image header before any pixels are decoded.",
	})
	Register(Definition{
		Key: KeyOrgsBannerMaxBytes, Category: CategorySecurity, Kind: KindInt, Default: "1048576",
		Env: "APP_ORGS_BANNER_MAX_BYTES", Apply: ApplyLive, CheckValue: intRangeCheck(16384, 4194304),
		Title:       "Organization banner image: largest upload",
		Description: "Most bytes an organization banner image upload may have, from 16384 to 4194304. The next upload uses a changed value.",
	})
	Register(Definition{
		Key: KeyOrgsBannerMaxDimension, Category: CategorySecurity, Kind: KindInt, Default: "4096",
		Env: "APP_ORGS_BANNER_MAX_DIMENSION", Apply: ApplyLive, CheckValue: intRangeCheck(256, 4096),
		Title:       "Organization banner image: largest side in pixels",
		Description: "Widest or tallest an organization banner image may be, from 256 to 4096 pixels. Checked from the image header before any pixels are decoded.",
	})
	Register(Definition{
		Key: KeyAccountAvatarMaxBytes, Category: CategorySecurity, Kind: KindInt, Default: "262144",
		Env: "APP_ACCOUNT_AVATAR_MAX_BYTES", Apply: ApplyLive, CheckValue: intRangeCheck(16384, 2097152),
		Title:       "Profile photo: largest upload",
		Description: "Most bytes a user profile photo upload may have, from 16384 to 2097152. The next upload uses a changed value.",
	})
	Register(Definition{
		Key: KeyAccountAvatarMaxDim, Category: CategorySecurity, Kind: KindInt, Default: "1024",
		Env: "APP_ACCOUNT_AVATAR_MAX_DIMENSION", Apply: ApplyLive, CheckValue: intRangeCheck(64, 4096),
		Title:       "Profile photo: largest side in pixels",
		Description: "Widest or tallest a user profile photo may be, from 64 to 4096 pixels. Checked from the image header before any pixels are decoded.",
	})
	Register(Definition{
		Key: KeyProfileGravatarEnabled, Category: CategorySecurity, Kind: KindBool, Default: "false",
		Env: "APP_PROFILE_GRAVATAR_ENABLED", Apply: ApplyLive,
		Title:       "Gravatar profile photos",
		Description: "Let the server fetch a Gravatar for users who turned Gravatar on and have no uploaded photo. Only a hash of the email goes to gravatar.com, browsers never contact it.",
	})
	Register(Definition{
		Key: KeyProfileGravatarTTL, Category: CategorySecurity, Kind: KindDuration, Default: "1h",
		Env: "APP_PROFILE_GRAVATAR_CACHE_TTL", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title:       "Gravatar cache lifetime",
		Description: "How long a fetched Gravatar, or a missing one, is kept in memory, from 1m to 24h.",
	})
	Register(Definition{
		Key: KeyProfileGravatarMax, Category: CategorySecurity, Kind: KindInt, Default: "256",
		Env: "APP_PROFILE_GRAVATAR_CACHE_MAX", Apply: ApplyLive, CheckValue: intRangeCheck(16, 500),
		Title:       "Gravatar cache size",
		Description: "Most Gravatar images kept in memory at once, from 16 to 500, which keeps the cache under about 64 MiB.",
	})
	Register(Definition{
		Key: KeyProfileImageURLImport, Category: CategorySecurity, Kind: KindBool, Default: "true",
		Env: "APP_PROFILE_IMAGE_URL_IMPORT_ENABLED", Apply: ApplyLive,
		Title:       "Import profile images from a URL",
		Description: "Let users give an https link for their photo or an organization banner. The server downloads, checks and re-encodes the image and never stores the link.",
	})
}
