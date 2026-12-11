package runtimesettings

// Keys for guided private access over a local Tailscale or WireGuard link.
const (
	KeyPrivateAccessEnabled   = "privateaccess.enabled"
	KeyPrivateAccessInterface = "privateaccess.interface"
)

func init() {
	// ref: 77afeaacfd5b
	Register(Definition{
		Key: KeyPrivateAccessEnabled, Category: CategoryNetworking, Kind: KindBool, Default: "false",
		Env: "APP_PRIVATE_ACCESS_ENABLED", Apply: ApplyLive,
		Title:       "Allow moving apps to the private address",
		Description: "When on, the private access page can bind chosen apps' published ports to this host's Tailscale or WireGuard address only. Off keeps the page read only.",
	})
	Register(Definition{
		Key: KeyPrivateAccessInterface, Category: CategoryNetworking, Kind: KindString, Default: "",
		Env: "APP_PRIVATE_ACCESS_INTERFACE", Apply: ApplyLive,
		Title:       "Private access interface",
		Description: "Name of the Tailscale or WireGuard interface to use when the host has more than one. Empty uses the only one found.",
	})
}
