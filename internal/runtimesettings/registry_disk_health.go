package runtimesettings

// Disk health history and scheduled self-tests.
const (
	KeyDiskHealthSample    = "disk_health.sample_interval"
	KeyDiskHealthRetention = "disk_health.retention"
	KeyDiskHealthRise      = "disk_health.rise_window"
	KeyDiskHealthShortTest = "disk_health.short_test_interval"
	KeyDiskHealthLongTest  = "disk_health.long_test_interval"
)

func init() {
	// ref: 7683c3d20b16
	reg := func(key, env, def, title, desc string) {
		kind, check := KindDuration, (func(string) error)(nil)
		// "0s" turns these off, which a duration kind refuses.
		if key == KeyDiskHealthSample || key == KeyDiskHealthShortTest || key == KeyDiskHealthLongTest {
			kind, check = KindString, checkNonNegativeDuration
		}
		Register(Definition{
			Key: key, Category: CategoryObservability, Kind: kind, CheckValue: check, Default: def, Env: env, Apply: ApplyLive,
			Title: title, Description: desc,
		})
	}
	reg(KeyDiskHealthSample, "APP_DISK_HEALTH_SAMPLE_INTERVAL", "6h", "Disk health sample interval",
		"How often SMART readings are stored for the history of each disk. 0 stops recording.")
	reg(KeyDiskHealthRetention, "APP_DISK_HEALTH_RETENTION", "2160h", "Disk health history kept",
		"How long stored SMART readings are kept.")
	reg(KeyDiskHealthRise, "APP_DISK_HEALTH_RISE_WINDOW", "720h", "Disk error rise window",
		"Warn when reallocated sectors, pending sectors or media errors grew within this period.")
	reg(KeyDiskHealthShortTest, "APP_DISK_HEALTH_SHORT_TEST_INTERVAL", "0s", "Short self-test interval",
		"How often each disk of this server runs a short self-test. 0 schedules none.")
	reg(KeyDiskHealthLongTest, "APP_DISK_HEALTH_LONG_TEST_INTERVAL", "0s", "Long self-test interval",
		"How often each disk of this server runs a long self-test, which takes hours. 0 schedules none.")
}
