package attention

// Findings that span several apps.
const (
	// KindErrorsAfterDeploy is errors that began right after an app's latest deploy.
	KindErrorsAfterDeploy = "errors_after_deploy"
	// KindErrorsSharedCause is errors of several apps that one app or database explains.
	KindErrorsSharedCause = "errors_shared_cause"
	// KindErrorsReturned is errors that were resolved and happen again.
	KindErrorsReturned = "errors_returned"
	// KindLanguageEOL is apps on a language version that gets no more security fixes.
	KindLanguageEOL = "language_eol"
	// KindUnsavedAppData is files an app wrote inside its container, which the next deploy deletes.
	KindUnsavedAppData = "unsaved_app_data"
	// KindMailStuck is queued mail that keeps failing.
	KindMailStuck = "mail_stuck"
	// KindMailRecordWrong is a mail setting that was right and is now wrong.
	KindMailRecordWrong = "mail_record_wrong"
	// KindMailQueueUnread is a mail queue that could not be read.
	KindMailQueueUnread = "mail_queue_unread"
	// KindMailCertFailed is a mail certificate that could not be ordered, renewed or installed.
	KindMailCertFailed = "mail_cert_failed"
	// KindMailCertEnding is a mail certificate that ends soon or has ended.
	KindMailCertEnding = "mail_cert_ending"
	// KindMailCertUntrusted is a self-signed certificate on public mail ports.
	KindMailCertUntrusted = "mail_cert_untrusted"
	// KindNodeOSEOL is a server whose operating system support ended or ends soon.
	KindNodeOSEOL = "node_os_eol"
	// KindNodeReboot is a server whose OS upgrade needs a reboot to take effect.
	KindNodeReboot = "node_reboot_pending"
)

// ref: a7c3e9480579
