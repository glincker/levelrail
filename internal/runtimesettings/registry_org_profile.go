package runtimesettings

import "time"

// Organization profile keys.
const (
	KeyOrgsAvatarMaxBytes          = "orgs.avatar_max_bytes"
	KeyOrgsAvatarMaxDimension      = "orgs.avatar_max_dimension"
	KeyOrgsBannerMaxBytes          = "orgs.banner_max_bytes"
	KeyOrgsBannerMaxDimension      = "orgs.banner_max_dimension"
	KeyAccountAvatarMaxBytes       = "account.avatar_max_bytes"
	KeyAccountAvatarMaxDim         = "account.avatar_max_dimension"
	KeyAccountAvatarImportMaxBytes = "account.avatar_import_max_bytes"
	KeyAccountAvatarImportMaxDim   = "account.avatar_import_max_dimension"
	KeyAccountAvatarMaxPixels      = "account.avatar_max_pixels"
	KeyAccountAvatarSize           = "account.avatar_size"
	KeyAccountAvatarSmallSize      = "account.avatar_small_size"
	KeyAccountAvatarPerHour        = "account.avatar_changes_per_hour"
	KeyProfileImageTimeout         = "profile.image_import_timeout"
	KeyProfileGravatarEnabled      = "profile.gravatar_enabled"
	KeyProfileGravatarTTL          = "profile.gravatar_cache_ttl"
	KeyProfileGravatarMax          = "profile.gravatar_cache_max"
	KeyProfileImageURLImport       = "profile.image_url_import_enabled"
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
		Key: KeyAccountAvatarImportMaxBytes, Category: CategorySecurity, Kind: KindInt, Default: "3145728",
		Env: "APP_ACCOUNT_AVATAR_IMPORT_MAX_BYTES", Apply: ApplyLive, CheckValue: intRangeCheck(16384, 10485760),
		Title:       "Profile photo from a URL: largest download",
		Description: "Most bytes the server downloads for a profile photo given as a link, from 16384 to 10485760. Only small re-encoded copies are kept.",
	})
	Register(Definition{
		Key: KeyAccountAvatarImportMaxDim, Category: CategorySecurity, Kind: KindInt, Default: "4096",
		Env: "APP_ACCOUNT_AVATAR_IMPORT_MAX_DIMENSION", Apply: ApplyLive, CheckValue: intRangeCheck(64, 8192),
		Title:       "Profile photo from a URL: largest side in pixels",
		Description: "Widest or tallest a downloaded profile photo may be, from 64 to 8192 pixels. Checked from the image header before any pixels are decoded.",
	})
	Register(Definition{
		Key: KeyAccountAvatarMaxPixels, Category: CategorySecurity, Kind: KindInt, Default: "8388608",
		Env: "APP_ACCOUNT_AVATAR_MAX_PIXELS", Apply: ApplyLive, CheckValue: intRangeCheck(4096, 25000000),
		Title:       "Profile photo: most pixels to decode",
		Description: "Width times height a profile photo may have before it is decoded, from 4096 to 25000000. It bounds the memory one photo can use, up to 20 bytes per pixel.",
	})
	Register(Definition{
		Key: KeyAccountAvatarSize, Category: CategorySecurity, Kind: KindInt, Default: "256",
		Env: "APP_ACCOUNT_AVATAR_SIZE", Apply: ApplyLive, CheckValue: intRangeCheck(64, 512),
		Title:       "Profile photo: stored size",
		Description: "Side in pixels of the stored square photo, from 64 to 512. The next photo uses a changed value.",
	})
	Register(Definition{
		Key: KeyAccountAvatarSmallSize, Category: CategorySecurity, Kind: KindInt, Default: "96",
		Env: "APP_ACCOUNT_AVATAR_SMALL_SIZE", Apply: ApplyLive, CheckValue: intRangeCheck(32, 256),
		Title:       "Profile photo: stored size for lists",
		Description: "Side in pixels of the second, smaller copy used in lists and menus, from 32 to 256. The next photo uses a changed value.",
	})
	Register(Definition{
		Key: KeyAccountAvatarPerHour, Category: CategorySecurity, Kind: KindInt, Default: "30",
		Env: "APP_ACCOUNT_AVATAR_CHANGES_PER_HOUR", Apply: ApplyLive, CheckValue: intRangeCheck(1, 1000),
		Title:       "Profile photo: changes per hour",
		Description: "How many photo uploads and link imports one user may try per hour, from 1 to 1000. Failed tries count.",
	})
	Register(Definition{
		Key: KeyProfileImageTimeout, Category: CategorySecurity, Kind: KindDuration, Default: "5s",
		Env: "APP_PROFILE_IMAGE_IMPORT_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, 30*time.Second),
		Title:       "Profile image import timeout",
		Description: "Longest the server spends downloading a profile image from a link, and longest it spends decoding a profile photo, from 1s to 30s.",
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
