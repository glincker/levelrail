package runtimesettings

// KeyEmailAppTestPerHour limits test messages sent over an app's attached sending provider.
const KeyEmailAppTestPerHour = "email.app_test_per_hour"

func init() {
	// ref: b3c3defa5098
	registerLimit(Definition{
		Key: KeyEmailAppTestPerHour, Category: CategorySecurity, Default: "10", Env: "APP_EMAIL_APP_TEST_PER_HOUR", Apply: ApplyLive,
		Title:       "App test emails per hour",
		Description: "How many test messages one account may send over apps' email settings in an hour, from 1 to 100.",
	}, 1, 100)
}
