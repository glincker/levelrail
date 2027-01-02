package main

// Opt-in via APP_MESH_ENABLED so a default control plane sees no new TUN device or DNS server.
// bootstrapLocalNode must create this node's row, since the mesh planner errors on an unknown self ID.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/dnsstatus"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/network"
	"github.com/glincker/levelrail/internal/profile"
	meshreconcile "github.com/glincker/levelrail/internal/reconcile/mesh"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	meshKeyFilename      = "mesh-node.key"
	localNodeIDFilename  = "mesh-node.id"
	defaultLocalNodeName = "local"
)

// meshEnabled resolves whether the mesh should start: APP_MESH_ENABLED pins
// it, else the setting saved from the dashboard or CLI, else off.
func meshEnabled(ctx context.Context, db *store.DB, logger *slog.Logger) bool {
	var saved store.MeshSetting
	if db != nil {
		s, err := db.GetMeshSetting(ctx)
		if err != nil {
			logger.Warn("mesh setting unreadable, treating as off", slog.String("error", err.Error()))
		}
		saved = s
	}
	if v := os.Getenv(network.EnvMeshEnabled); v != "" {
		if _, known := network.ParseEnabled(v); !known {
			logger.Warn("unrecognised mesh setting, treating as off", slog.String("env", network.EnvMeshEnabled), slog.String("value", v))
		}
	}
	on, _ := network.ResolveEnabledWithProfile(os.LookupEnv, saved.Enabled, saved.Set, profile.For(profile.Active()).Mesh)
	return on
}

// Defaults to an unprivileged port so the process can bind without root.
func meshDNSAddr() string {
	return network.ResolveDNSAddr(os.LookupEnv)
}

// An invalid override is treated as absent so the control plane still starts.
func meshCIDR(logger *slog.Logger) netip.Prefix {
	raw := os.Getenv("APP_MESH_CIDR")
	if raw == "" {
		return netip.Prefix{}
	}
	p, err := netip.ParsePrefix(raw)
	if err != nil {
		logger.Warn("ignoring invalid APP_MESH_CIDR", slog.String("value", raw), slog.String("error", err.Error()))
		return netip.Prefix{}
	}
	return p
}

// The key is persisted because regenerating on restart would change this node's mesh identity.
func loadOrGenerateMeshKey(dataDir string) (network.Key, error) {
	if err := os.MkdirAll(dataDir, 0o750); err != nil { //nolint:gosec // operator-controlled startup config, not user input
		return network.Key{}, err
	}
	path := filepath.Join(dataDir, meshKeyFilename)

	raw, err := os.ReadFile(path) //nolint:gosec // operator-controlled data directory path, not user input
	if err == nil {
		key, parseErr := network.ParseKey(string(raw))
		if parseErr != nil {
			return network.Key{}, fmt.Errorf("parse persisted mesh key: %w", parseErr)
		}
		return key, nil
	}

	key, err := network.GeneratePrivateKey()
	if err != nil {
		return network.Key{}, fmt.Errorf("generate mesh key: %w", err)
	}
	if err := persistMeshKey(dataDir, key); err != nil {
		return network.Key{}, err
	}
	return key, nil
}

// Shared by first-run generation and key rotation so both write the key the same way.
func persistMeshKey(dataDir string, key network.Key) error {
	path := filepath.Join(dataDir, meshKeyFilename)
	if err := os.WriteFile(path, []byte(key.String()), 0o600); err != nil { //nolint:gosec // operator-controlled data directory path, not user input
		return fmt.Errorf("persist mesh key: %w", err)
	}
	return nil
}

// The ID is the nodes table key and DNS label, so it must survive restarts unchanged.
func loadOrGenerateLocalNodeID(dataDir string) (string, error) {
	if err := os.MkdirAll(dataDir, 0o750); err != nil { //nolint:gosec // operator-controlled startup config, not user input
		return "", err
	}
	path := filepath.Join(dataDir, localNodeIDFilename)

	raw, err := os.ReadFile(path) //nolint:gosec // operator-controlled data directory path, not user input
	if err == nil && len(raw) > 0 {
		return string(raw), nil
	}

	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate local node id: %w", err)
	}
	id := "local_" + hex.EncodeToString(buf)
	if err := os.WriteFile(path, []byte(id), 0o600); err != nil { //nolint:gosec // operator-controlled data directory path, not user input
		return "", fmt.Errorf("persist local node id: %w", err)
	}
	return id, nil
}

// readLocalNodeID returns the persisted local node ID, or "" before one exists.
func readLocalNodeID(dataDir string) string {
	raw, err := os.ReadFile(filepath.Join(dataDir, localNodeIDFilename)) //nolint:gosec // operator-controlled data directory path, not user input
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// LastSeenAt is set now, or the local node reads Offline until its first heartbeat.
func bootstrapLocalNode(ctx context.Context, db *store.DB, id string) error {
	_, err := db.GetNode(ctx, id)
	if err == nil {
		return recoverLocalNode(ctx, db, id)
	}
	if !errors.Is(err, store.ErrNodeNotFound) {
		return fmt.Errorf("look up local node: %w", err)
	}

	name := defaultLocalNodeName
	if hostname, hostErr := os.Hostname(); hostErr == nil && hostname != "" {
		name = hostname
	}

	now := time.Now()
	n := store.Node{
		ID:         id,
		Name:       name,
		Status:     store.NodeStatusOnline,
		LastSeenAt: &now,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := db.SaveNode(ctx, n); err != nil {
		if errors.Is(err, store.ErrNodeNameTaken) {
			n.Name = id
			return db.SaveNode(ctx, n)
		}
		return fmt.Errorf("save local node: %w", err)
	}
	return nil
}

// recoverLocalNode refreshes an existing local node on startup so a restart
// that outlasted the heartbeat timeout does not leave it Offline.
func recoverLocalNode(ctx context.Context, db *store.DB, id string) error {
	if err := db.TouchNodeLastSeen(ctx, id); err != nil {
		return fmt.Errorf("refresh local node heartbeat: %w", err)
	}
	return markLocalNodeOnline(ctx, db, id)
}

// markLocalNodeOnline sets the local node Online when it is not. The node-health
// controller only ever flips Online to Offline, and the local node has no agent
// session that would flip it back, so a fresh heartbeat must restore it here.
func markLocalNodeOnline(ctx context.Context, db *store.DB, id string) error {
	n, err := db.GetNode(ctx, id)
	if err != nil {
		return fmt.Errorf("look up local node: %w", err)
	}
	if n.Status == store.NodeStatusOnline {
		return nil
	}
	if err := db.UpdateNodeStatus(ctx, id, store.NodeStatusOnline); err != nil {
		return fmt.Errorf("mark local node online: %w", err)
	}
	return nil
}

// Without this, nodehealth marks the local node Offline after boot and it never recovers.
func localNodeHeartbeat(ctx context.Context, db *store.DB, id string, interval time.Duration, logger *slog.Logger) {
	loop := footprint.Track("local node heartbeat", interval)
	defer loop.Active()()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			start := time.Now()
			if err := db.TouchNodeLastSeen(ctx, id); err != nil {
				loop.Observe(start, err)
				logger.Error("local node heartbeat failed", slog.String("error", err.Error()))
				continue
			}
			err := markLocalNodeOnline(ctx, db, id)
			loop.Observe(start, err)
			if err != nil {
				logger.Error("local node status recovery failed", slog.String("node_id", id), slog.String("error", err.Error()))
			}
		}
	}
}

// A nil *meshSetup means mesh is disabled and no mesh controller is built.
type meshSetup struct {
	localNodeID string
	coordinator *network.Coordinator
	resolver    *network.Resolver
	hubHost     *network.HubHostResolver
	dnsServer   *network.DNSServer
	// Never nil when meshSetup is non-nil: NewDevice always returns a usable Mesh.
	device network.Mesh
	// Use the actually bound address, which can differ from the configured one.
	dnsAddr  netip.AddrPort
	close    func()
	settings *runtimesettings.Service
	// gatewayDNS is set at boot when the bridge gateway resolver is wired.
	gatewayDNS *meshGatewayDNS
	queryLog   *network.QueryLog
}

// meshApplyPolicy bounds each mesh config push; values come from runtime settings so changes apply on the next pass.
func meshApplyPolicy(settings *runtimesettings.Service) agent.ApplyPolicy {
	return agent.ApplyPolicy{
		Timeout: func() time.Duration {
			return runtimesettings.ClampMeshApplyTimeout(settings.Duration(context.Background(), runtimesettings.KeyMeshApplyTimeout))
		},
		Retries: func() int {
			return runtimesettings.ClampMeshApplyRetries(settings.Int(context.Background(), runtimesettings.KeyMeshApplyRetries))
		},
		Backoff: func() time.Duration {
			return runtimesettings.ClampMeshApplyRetryDelay(settings.Duration(context.Background(), runtimesettings.KeyMeshApplyRetryDelay))
		},
	}
}

// wireMeshWake makes node joins, leaves and endpoint changes request a reconcile pass instead of waiting for the resync tick.
func wireMeshWake(meshCfg *meshSetup, nudge func(), registry *agent.Registry, endpoints *meshEndpointBook) {
	if meshCfg == nil || nudge == nil {
		return
	}
	waker := meshreconcile.NewWaker(nudge, func() time.Duration {
		return runtimesettings.ClampMeshWakeDebounce(meshCfg.settings.Duration(context.Background(), runtimesettings.KeyMeshWakeDebounce))
	})
	registry.SetChangeHook(func(string) { waker.Wake() })
	endpoints.SetWake(waker.Wake)
}

// Returns (nil, nil) when disabled, so an operator who did not opt in sees nothing new.
// Device failures never fail startup, but config errors (bad key, taken DNS port) do.
func setupMesh(ctx context.Context, db *store.DB, b *brand.Brand, dataDir string, agentRegistry *agent.Registry, shared *runtimesettings.Service, logger *slog.Logger) (*meshSetup, error) {
	if !meshEnabled(ctx, db, logger) {
		return nil, nil
	}

	key, err := loadOrGenerateMeshKey(dataDir)
	if err != nil {
		return nil, fmt.Errorf("mesh key: %w", err)
	}
	localNodeID, err := loadOrGenerateLocalNodeID(dataDir)
	if err != nil {
		return nil, fmt.Errorf("local node id: %w", err)
	}
	if err := bootstrapLocalNode(ctx, db, localNodeID); err != nil {
		return nil, fmt.Errorf("bootstrap local node: %w", err)
	}

	// Port 53 mesh DNS binds the mesh address, so only then is the device needed before the first peer.
	newDevice := network.NewLazyDevice
	if network.DNSPort(meshDNSAddr()) == dockerNameserverPort {
		newDevice = network.NewDevice
	}
	device, err := newDevice(ctx, network.SystemProbe{},
		network.WithLogger(logger), network.WithShortName(b.ShortName),
		network.WithLinkConfigurator(network.SystemLinkConfigurator{}))
	if err != nil {
		return nil, fmt.Errorf("bring up mesh device: %w", err)
	}

	localSink, err := network.NewLocalSink(localNodeID, device, key,
		network.WithKeyPersistFunc(func(newKey network.Key) error {
			return persistMeshKey(dataDir, newKey)
		}))
	if err != nil {
		_ = device.Close()
		return nil, fmt.Errorf("build local mesh sink: %w", err)
	}
	// GRPCSink serves remote nodes and LocalSink serves this node, combined via MultiSink.
	// The API's shared service, so live mesh settings apply without a restart.
	hubSettings := shared
	if hubSettings == nil {
		hubSettings = runtimesettings.New(db, os.LookupEnv)
	}
	sink := network.NewMultiSink(localNodeID, localSink, agent.NewGRPCSink(agentRegistry, agent.WithApplyPolicy(meshApplyPolicy(hubSettings))))
	coordinator := network.NewCoordinator(sink, network.PlanOptions{MeshCIDR: meshCIDR(logger)},
		network.WithCoordinatorLogger(logger))
	hubHost := network.NewHubHostResolver(network.HubHostConfig{
		TTL: func() time.Duration {
			return hubSettings.Duration(context.Background(), runtimesettings.KeyMeshHubResolveTTL)
		},
		StaleMax: func() time.Duration {
			return hubSettings.Duration(context.Background(), runtimesettings.KeyMeshHubStaleMax)
		},
		Timeout: func() time.Duration { return dnsstatus.OptionsFromEnv().Timeout },
	})
	hubSync := &meshHubSyncer{resolver: hubHost, rec: coordinator, nodeID: localNodeID, logger: logger}
	hubRefresh := func(c context.Context) { hubSync.Sync(c, advertiseHostFromStore(c, db)) }
	// Bounded and non-fatal: a slow resolver must not stall boot.
	firstCtx, cancelFirst := context.WithTimeout(ctx, dnsstatus.OptionsFromEnv().Timeout)
	guardedHubRefresh(firstCtx, logger, hubRefresh)
	cancelFirst()

	// Lowercased because Resolver.Authoritative compares lowercased query names verbatim.
	zone := strings.ToLower(b.ShortName)
	if zone == "" {
		zone = defaultLocalNodeName
	}
	resolver := network.NewResolver(zone)
	dnsServer := network.NewDNSServer(resolver, logger)
	dnsAddr := meshDNSAddr()
	if err := dnsServer.Start(ctx, dnsAddr); err != nil {
		_ = device.Close()
		return nil, fmt.Errorf("start mesh dns server on %q: %w", dnsAddr, err)
	}

	heartbeatCtx, cancelHeartbeat := context.WithCancel(ctx)
	go localNodeHeartbeat(heartbeatCtx, db, localNodeID, nodeHeartbeatInterval(), logger)
	hubCtx, cancelHub := context.WithCancel(ctx)
	go runMeshHubRefresh(hubCtx, logger, hubHost.TTL, hubRefresh)

	logger.Info("mesh networking enabled",
		slog.String("local_node_id", localNodeID),
		slog.String("dns_addr", dnsAddr))

	return &meshSetup{
		localNodeID: localNodeID,
		coordinator: coordinator,
		resolver:    resolver,
		hubHost:     hubHost,
		device:      device,
		dnsAddr:     dnsServer.Addr(),
		dnsServer:   dnsServer,
		settings:    hubSettings,
		close: func() {
			cancelHeartbeat()
			cancelHub()
			if err := dnsServer.Close(); err != nil {
				logger.Error("closing mesh dns server", slog.String("error", err.Error()))
			}
			if err := device.Close(); err != nil {
				logger.Error("closing mesh device", slog.String("error", err.Error()))
			}
		},
	}, nil
}

// Docker rejects an ip:port nameserver at container start, so containers can only use port 53.
const dockerNameserverPort = 53

// Returns "" when no usable address exists; controllers treat "" as no DNS override.
// The default high DNS port therefore means no override, since containers cannot reach it.
func containerDNSAddr(ctx context.Context, client *docker.Client, meshCfg *meshSetup, logger *slog.Logger) string {
	if meshCfg == nil || !meshCfg.dnsAddr.IsValid() {
		return ""
	}
	if meshCfg.dnsAddr.Port() != dockerNameserverPort {
		logger.Info("mesh dns: not bound to port 53, so no container can be pointed at it "+
			"(neither Docker's DNS config nor a container's own resolver supports a non-standard nameserver port); "+
			"containers will use Docker's own resolver until APP_MESH_DNS_ADDR is set to bind :53",
			slog.Int("bound_port", int(meshCfg.dnsAddr.Port())))
		return ""
	}

	bctx, bcancel := context.WithTimeout(ctx, bootDockerCallTimeout)
	gateway, err := client.BridgeGatewayIP(bctx)
	bcancel()
	if err != nil {
		logger.Warn("mesh dns: could not resolve a container-reachable address, containers will use Docker's own resolver",
			slog.String("error", err.Error()))
		return ""
	}

	return gateway
}

// meshHubHostNeedsIP is true for a non-empty advertise host that is not an IP
// literal; WireGuard endpoints are not resolved, so a name breaks the mesh.
func meshHubHostNeedsIP(host string) bool {
	if host == "" || host == "localhost" {
		return false
	}
	_, err := netip.ParseAddr(host)
	return err != nil
}

// meshHubEndpoint is the control plane's own WireGuard endpoint as agents
// must dial it: the advertise host plus the mesh UDP port. Empty for a
// loopback or blank host, which no remote agent can reach.
func meshHubEndpoint(host string, port int) string {
	if host == "" {
		return ""
	}
	if ip, err := netip.ParseAddr(host); err == nil && ip.IsLoopback() {
		return ""
	}
	if host == "localhost" {
		return ""
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}
