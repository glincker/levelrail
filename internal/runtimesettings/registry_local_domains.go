package runtimesettings

// KeyIngressAllowLocalDomains lets on-premise installs reach the server on a private DNS name.
const KeyIngressAllowLocalDomains = "ingress.allow_local_domains"

func init() {
	// ref: d530f3664302
	Register(Definition{
		Key: KeyIngressAllowLocalDomains, Category: CategoryNetworking, Kind: KindBool, Default: "true",
		Apply:       ApplyLive,
		Title:       "Allow local domain names",
		Description: "Accept private names such as app.corp, app.lan or app.internal as the domain this server is reached on. They never go to a public certificate authority: an own certificate that covers them is served, else the internal CA. Turn off to require a public domain.",
	})
}
