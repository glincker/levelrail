package runtimesettings

import "time"

// Limits on listing and removing unfinished uploads of app storage buckets.
const (
	KeyBucketUnfinishedMinAge  = "bucket_unfinished.min_age"
	KeyBucketUnfinishedListMax = "bucket_unfinished.list_max"
	BucketUnfinishedMinAgeDef  = 168 * time.Hour
	BucketUnfinishedListMaxDef = 500
)

func init() {
	// ref: 230c845778a6
	// The floor of a day keeps an upload that is still running out of reach.
	Register(Definition{
		Key: KeyBucketUnfinishedMinAge, Category: CategoryRetention, Kind: KindDuration, Default: "168h",
		Env: "APP_BUCKET_UNFINISHED_MIN_AGE", Apply: ApplyLive, CheckValue: durationRangeCheck(24*time.Hour, 8760*time.Hour),
		Title:       "Youngest unfinished upload that may be removed",
		Description: "How long an upload must have received no data before it can be removed from a storage bucket, from 24h to 8760h. Removing one that is still running stops it, and it must start again.",
	})
	Register(Definition{
		Key: KeyBucketUnfinishedListMax, Category: CategoryRetention, Kind: KindInt, Default: "500",
		Env: "APP_BUCKET_UNFINISHED_LIST_MAX", Apply: ApplyLive, CheckValue: intRangeCheck(10, 1000),
		Title:       "Unfinished uploads read per bucket",
		Description: "Most unfinished uploads one check lists and one removal takes, from 10 to 1000.",
	})
}
