package runtimesettings

import "time"

// KeyAccountsUndoWindow is how long a removed login waits for confirmation.
const KeyAccountsUndoWindow = "accounts.undo_window"

func init() {
	// ref: adb7f5c86bf0
	Register(Definition{
		Key: KeyAccountsUndoWindow, Category: CategoryObservability, Kind: KindDuration, Default: "5m",
		Env: "APP_ACCOUNTS_UNDO_WINDOW", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, time.Hour),
		Title:       "Server login removal undo window",
		Description: "A removed SSH key or locked account is put back unless you confirm within this time that you can still log in.",
	})
}
