package runtimesettings

// Limits for replica promotion, node capacity reservations and alert runbooks. All apply live.
const (
	KeyDatabasePromoteMaxLagSeconds = "databases.promote_max_lag_seconds"
	KeyDatabasePromoteExecute       = "databases.promote_execute"
	KeyNodesReserveMaxPercent       = "nodes.reserve_max_percent"
	KeyAlertRunbookMaxChars         = "alerts.runbook_max_chars"
	KeyNodesMaintenanceMaxDays      = "nodes.maintenance_max_days"
)

func init() {
	// ref: 56a6ff374ed0
	registerLimit(Definition{
		Key: KeyDatabasePromoteMaxLagSeconds, Category: CategoryDeploys, Default: "30", Apply: ApplyLive,
		Title:       "Replica promotion: most lag",
		Description: "A read replica whose replication lag is above this many seconds, or unknown, cannot be promoted to primary. From 1 to 86400.",
	}, 1, 86400)
	Register(Definition{
		Key: KeyDatabasePromoteExecute, Category: CategoryDeploys, Kind: KindBool, Default: "false", Apply: ApplyLive,
		Title:       "Replica promotion: carry out requests",
		Description: "When on, an operator can run a recorded replica promotion request. When off, a request is only recorded.",
	})
	registerLimit(Definition{
		Key: KeyNodesReserveMaxPercent, Category: CategoryDeploys, Default: "50", Apply: ApplyLive,
		Title:       "Node reservations: most reserved share",
		Description: "The most of a node's CPU or memory that named reservations may hold back from placement, in percent. From 1 to 90.",
	}, 1, 90)
	registerLimit(Definition{
		Key: KeyAlertRunbookMaxChars, Category: CategoryObservability, Default: "2000", Apply: ApplyLive,
		Title:       "Alert runbook length",
		Description: "Most characters in the markdown runbook of an alert rule. It rides on every notification and Inbox item. From 100 to 20000.",
	}, 100, 20000)
	registerLimit(Definition{
		Key: KeyNodesMaintenanceMaxDays, Category: CategoryDeploys, Default: "14", Apply: ApplyLive,
		Title:       "Node maintenance: longest window",
		Description: "The longest a node maintenance window may last, in days. A window cordons the node and mutes its alerts. From 1 to 30.",
	}, 1, 30)
}
