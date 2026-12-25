package runtimesettings

// Keys for the certificate of the mail server and its automatic renewal.
const (
	KeyMailCertCheck     = "mail.cert_check_minutes"
	KeyMailCertWarn      = "mail.cert_warn_days"
	KeyMailCertUrgent    = "mail.cert_urgent_days"
	KeyMailCertOrderWait = "mail.cert_order_wait_minutes"
	KeyMailCertRetry     = "mail.cert_retry_minutes"
	KeyMailCertRetryMax  = "mail.cert_retry_max_minutes"
)

func init() {
	// ref: 699fc518d596
	registerLimit(Definition{
		Key: KeyMailCertCheck, Category: CategoryNetworking, Default: "60", Env: "APP_MAIL_CERT_CHECK_MINUTES", Apply: ApplyLive,
		Title:       "Mail certificate: check",
		Description: "Minutes between checks of the certificate the mail server shows. A renewed certificate is installed at the latest by the next check. From 5 to 1440.",
	}, 5, 1440)
	registerLimit(Definition{
		Key: KeyMailCertWarn, Category: CategoryNetworking, Default: "14", Env: "APP_MAIL_CERT_WARN_DAYS", Apply: ApplyLive,
		Title:       "Mail certificate: warn before the end",
		Description: "Days before its end date a mail certificate is shown under needs attention. From 1 to 60.",
	}, 1, 60)
	registerLimit(Definition{
		Key: KeyMailCertUrgent, Category: CategoryNetworking, Default: "5", Env: "APP_MAIL_CERT_URGENT_DAYS", Apply: ApplyLive,
		Title:       "Mail certificate: ignore the restart window",
		Description: "In this many last days before the old mail certificate ends, a renewed one is installed outside the restart window too. From 1 to 30.",
	}, 1, 30)
	registerLimit(Definition{
		Key: KeyMailCertOrderWait, Category: CategoryNetworking, Default: "10", Env: "APP_MAIL_CERT_ORDER_WAIT_MINUTES", Apply: ApplyLive,
		Title:       "Mail certificate: wait for an order",
		Description: "Minutes to wait for the certificate authority before an order counts as failed. No second order starts in this time. From 2 to 120.",
	}, 2, 120)
	registerLimit(Definition{
		Key: KeyMailCertRetry, Category: CategoryNetworking, Default: "30", Env: "APP_MAIL_CERT_RETRY_MINUTES", Apply: ApplyLive,
		Title:       "Mail certificate: first wait after a failure",
		Description: "Minutes before a failed order or installation can be tried again. The wait doubles with every failure. From 5 to 1440.",
	}, 5, 1440)
	registerLimit(Definition{
		Key: KeyMailCertRetryMax, Category: CategoryNetworking, Default: "1440", Env: "APP_MAIL_CERT_RETRY_MAX_MINUTES", Apply: ApplyLive,
		Title:       "Mail certificate: longest wait after failures",
		Description: "The wait between tries never grows past this many minutes. From 60 to 10080.",
	}, 60, 10080)
}
