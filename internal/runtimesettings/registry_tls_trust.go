package runtimesettings

// Own root CA trust settings.
const (
	KeyTLSTrustInjectIntoBuilds = "tls.trust.inject_into_builds"
	KeyTLSTrustPushToAgents     = "tls.trust.push_to_agents"
)

func init() {
	// ref: 7ff7f785edf2
	Register(Definition{
		Key: KeyTLSTrustInjectIntoBuilds, Category: CategorySecurity, Kind: KindBool, Default: "true",
		Apply:       ApplyLive,
		Title:       "Trusted root CAs in builds",
		Description: "Point SSL_CERT_FILE and GIT_SSL_CAINFO of build and git child processes at the bundle of system roots plus your own root CAs.",
	})
	Register(Definition{
		Key: KeyTLSTrustPushToAgents, Category: CategorySecurity, Kind: KindBool, Default: "true",
		Apply:       ApplyLive,
		Title:       "Send trusted root CAs to agents",
		Description: "Send your own root CAs to every connected agent for its outbound HTTPS. The agent link to this server keeps its own enrollment CA.",
	})
}
