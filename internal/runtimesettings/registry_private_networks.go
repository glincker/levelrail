package runtimesettings

// Outbound destinations refuse private addresses unless one of these is on.
const (
	KeyExportAllowPrivate  = "networking.export_allow_private"
	KeyImportAllowPrivate  = "networking.import_allow_private"
	KeyImportAllowLoopback = "networking.import_allow_loopback"
	KeyNotifyAllowPrivate  = "networking.notify_allow_private"
)

func init() {
	// ref: 26770df8afc6
	allow := func(key, env, title, desc string) {
		Register(Definition{
			Key: key, Category: CategorySecurity, Kind: KindBool, Default: "false", Env: env,
			Apply: ApplyLive, Risk: RiskWeakensSecurity, TrueIsWeaker: true, Title: title, Description: desc,
		})
	}
	allow(KeyExportAllowPrivate, "APP_EXPORT_ALLOW_PRIVATE_NETWORKS", "Exports to private networks",
		"Lets log, audit and metric exports and event hooks reach private and loopback addresses, for a collector on the same network. The next connection uses a changed value.")
	allow(KeyImportAllowPrivate, "APP_IMPORT_ALLOW_PRIVATE_NETWORKS", "Imports from private networks",
		"Lets a platform import read a source on a private address. The import request must also ask for it. Metadata and link-local addresses stay refused.")
	allow(KeyImportAllowLoopback, "APP_IMPORT_ALLOW_LOOPBACK", "Imports from this server",
		"Lets a platform import read a source on a loopback address of this server. The import request must also ask for it.")
	allow(KeyNotifyAllowPrivate, "APP_NOTIFY_ALLOW_PRIVATE_NETWORKS", "Notifications to private networks",
		"Lets notification channels and every other guarded outbound request that shares this switch, such as exports and model endpoints, reach private and loopback addresses. The next connection uses a changed value.")
}
