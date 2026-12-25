package runtimesettings

import "time"

// Registered keys for moving apps to a new domain.
const (
	KeyDomainMovesGroupSize    = "domain_moves.group_size"
	KeyDomainMovesMaxHosts     = "domain_moves.max_hosts"
	KeyDomainMovesServeTimeout = "domain_moves.serve_timeout"
	KeyDomainMovesPollInterval = "domain_moves.poll_interval"
	KeyDomainMovesUndoWindow   = "domain_moves.undo_window"
)

func init() {
	// ref: 5706f2eb0f5d
	Register(Definition{
		Key: KeyDomainMovesGroupSize, Category: CategoryNetworking, Kind: KindInt, Default: "3",
		Env: "APP_DOMAIN_MOVES_GROUP_SIZE", Apply: ApplyLive, CheckValue: intRangeCheck(1, 20),
		Title:       "Domain move: hosts per group",
		Description: "How many new hosts a domain move adds before it waits for them to serve, from 1 to 20. A small group keeps certificate and DNS provider requests apart. The next group uses a changed value.",
	})
	Register(Definition{
		Key: KeyDomainMovesMaxHosts, Category: CategoryNetworking, Kind: KindInt, Default: "100",
		Env: "APP_DOMAIN_MOVES_MAX_HOSTS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 500),
		Title:       "Domain move: most hosts per move",
		Description: "The largest number of hosts one domain move takes on, from 1 to 500. A larger plan is refused; name fewer apps. The next plan uses a changed value.",
	})
	Register(Definition{
		Key: KeyDomainMovesServeTimeout, Category: CategoryNetworking, Kind: KindDuration, Default: "5m",
		Env: "APP_DOMAIN_MOVES_SERVE_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, time.Hour),
		Title:       "Domain move: wait for a step",
		Description: "How long a domain move waits for a group of new hosts to serve over HTTPS, or for an app to be healthy again, from 1s to 1h. The next wait uses a changed value.",
	})
	Register(Definition{
		Key: KeyDomainMovesPollInterval, Category: CategoryNetworking, Kind: KindDuration, Default: "5s",
		Env: "APP_DOMAIN_MOVES_POLL_INTERVAL", Apply: ApplyLive, CheckValue: durationRangeCheck(10*time.Millisecond, time.Minute),
		Title:       "Domain move: check interval",
		Description: "How often a domain move checks whether a step is finished, from 10ms to 1m. The next check uses a changed value.",
	})
	Register(Definition{
		Key: KeyDomainMovesUndoWindow, Category: CategoryRetention, Kind: KindDuration, Default: "720h",
		Env: "APP_DOMAIN_MOVES_UNDO_WINDOW", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Hour, 365*24*time.Hour),
		Title:       "Domain move: keep old variable values",
		Description: "How long the encrypted old variable values of a domain move are kept so an undo can put them back, from 1h to 8760h. After that an undo no longer changes variables. The next move or read uses a changed value.",
	})
}
