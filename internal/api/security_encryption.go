package api

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const (
	encryptionMaxRows        = 200
	encryptionProxyFreshness = 24 * time.Hour
	encryptionHistoryDepth   = 5
)

type encryptionRow struct {
	ID        string          `json:"id"`
	Name      string          `json:"name,omitempty"`
	Aspect    string          `json:"aspect,omitempty"`
	State     encryptionState `json:"state"`
	Code      string          `json:"code"`
	Reason    string          `json:"reason"`
	HowTo     string          `json:"how_to,omitempty"`
	Link      string          `json:"link,omitempty"`
	ExpiresAt *time.Time      `json:"expires_at,omitempty"`
}

type encryptionSection struct {
	ID    string          `json:"id"`
	Total int             `json:"total"`
	Rows  []encryptionRow `json:"rows"`
}

type encryptionReport struct {
	CheckedAt time.Time           `json:"checked_at"`
	Sections  []encryptionSection `json:"sections"`
}

func encRow(id string, state encryptionState, code string) encryptionRow {
	// ref: 5f8a32020f6e
	t := encryptionCatalog[code]
	return encryptionRow{ID: id, Name: id, State: state, Code: code, Reason: t.reason, HowTo: t.howTo, Link: t.link}
}

func encSection(id string, rows []encryptionRow) encryptionSection {
	total := len(rows)
	if total > encryptionMaxRows {
		rows = rows[:encryptionMaxRows]
	}
	if rows == nil {
		rows = []encryptionRow{}
	}
	return encryptionSection{ID: id, Total: total, Rows: rows}
}

func encUnavailable(id string) []encryptionRow {
	return []encryptionRow{encRow(id, encryptionUnknown, "source_unavailable")}
}

// handleSecurityEncryption handles GET /api/v1/security/encryption: the
// per path encryption state read from live state. It never returns key material.
func (rt *Router) handleSecurityEncryption(w http.ResponseWriter, r *http.Request) {
	ctx, now := r.Context(), time.Now().UTC()
	nodes, nodesErr := rt.nodes.ListNodes(ctx)
	dbs, dbsErr := rt.databases.ListDesiredDatabases(ctx)
	agents, mesh := encUnavailable("agents"), encUnavailable("mesh")
	if nodesErr == nil {
		agents, mesh = rt.encryptionAgents(nodes, now), rt.encryptionMesh(ctx, nodes, now)
	}
	databases := encUnavailable("databases")
	if dbsErr == nil {
		databases = rt.encryptionDatabases(ctx, dbs)
	}
	writeJSON(w, http.StatusOK, encryptionReport{CheckedAt: now, Sections: []encryptionSection{
		encSection("access", []encryptionRow{encryptionAccess(r)}),
		encSection("ingress", rt.encryptionIngress(ctx, now)),
		encSection("agents", agents),
		encSection("mesh", mesh),
		encSection("same_host", []encryptionRow{encRow("same_host", encryptionOff, "same_host_isolated")}),
		encSection("databases", databases),
		encSection("backups", rt.encryptionBackups(ctx, dbs)),
		encSection("secrets", rt.encryptionSecrets()),
	}})
}

// encryptionAccess judges only the connection this request arrived on.
func encryptionAccess(r *http.Request) encryptionRow {
	if r.TLS != nil {
		return encRow("request", encryptionOn, "access_tls")
	}
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") && peerIsTrustedProxy(r) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if ip := net.ParseIP(host); requestFromIngress(r) || (err == nil && ip != nil && ip.IsLoopback()) {
			return encRow("request", encryptionOn, "access_tls_local_proxy")
		}
		return encRow("request", encryptionUnknown, "access_tls_remote_proxy")
	}
	return encRow("request", encryptionOff, "access_plain")
}

func (rt *Router) encryptionIngress(ctx context.Context, now time.Time) []encryptionRow {
	domains, err := rt.domains.ListServiceDomains(ctx)
	if err != nil {
		return encUnavailable("ingress")
	}
	settings, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return encUnavailable("ingress")
	}
	certs, err := alerting.ListCertificates(ctx, rt.certs, rt.certWarningWindow(), now, rt.logger)
	if err != nil {
		return encUnavailable("ingress")
	}
	byName := map[string]alerting.CertInfo{}
	for _, c := range certs {
		for _, n := range append([]string{c.Domain}, c.SANs...) {
			if k := strings.ToLower(n); byName[k].NotAfter.Before(c.NotAfter) {
				byName[k] = c
			}
		}
	}
	custom := map[string]bool{}
	if rt.domainTLSCert != nil {
		if custom, err = rt.customTLSCertDomains(ctx); err != nil {
			return encUnavailable("ingress")
		}
	}
	verified := map[string]store.ProxyRouteStatus{}
	if rt.proxyIntegration != nil && rt.proxyIntegration.store != nil {
		if routes, rerr := rt.proxyIntegration.store.ListProxyRouteStatus(ctx); rerr == nil {
			for _, p := range routes {
				verified[strings.ToLower(p.Domain)] = p
			}
		}
	}
	snap := rt.tlsSnapshot(ctx)
	names := []string{}
	if settings.PrimaryDomain != "" {
		names = append(names, strings.ToLower(settings.PrimaryDomain))
	}
	for _, d := range domains {
		names = append(names, strings.ToLower(d.Domain))
	}
	slices.Sort(names)
	var rows []encryptionRow
	for _, name := range slices.Compact(names) {
		var row encryptionRow
		c, has := byName[name]
		switch {
		case settings.TLSTerminatedUpstream || snap.ProxyManaged(name):
			p := verified[name]
			if p.Reachable && p.CertNotAfter.After(now) && now.Sub(p.VerifiedAt) <= encryptionProxyFreshness {
				row = encRow(name, encryptionOn, "ingress_proxy_verified")
				row.ExpiresAt = &p.CertNotAfter
			} else {
				row = encRow(name, encryptionUnknown, "ingress_proxy_unverified")
			}
		case !has:
			row = encRow(name, encryptionUnknown, "ingress_no_cert")
		default:
			code := "ingress_cert_acme"
			switch {
			case !c.NotAfter.After(now):
				code = "ingress_cert_expired"
			case custom[name]:
				code = "ingress_cert_uploaded"
			case isInternalIssuer(c.Issuer):
				code = "ingress_cert_internal"
			}
			row = encRow(name, encryptionUnknown, code)
			row.ExpiresAt = &c.NotAfter
		}
		rows = append(rows, row)
	}
	return rows
}

func (rt *Router) encryptionAgents(nodes []store.Node, now time.Time) []encryptionRow {
	var rows []encryptionRow
	for _, n := range nodes {
		if n.ID == rt.localNodeID || n.Role == store.NodeRoleClusterAgent {
			continue
		}
		var row encryptionRow
		switch {
		case n.Status != store.NodeStatusOnline:
			row = encRow(n.ID, encryptionUnknown, "agent_offline")
		case n.CertRevokedAt != nil || (n.CertNotAfter != nil && !n.CertNotAfter.After(now)):
			row = encRow(n.ID, encryptionUnknown, "agent_cert_problem")
		default:
			row = encRow(n.ID, encryptionOn, "agent_mtls")
		}
		row.Name, row.ExpiresAt = n.Name, n.CertNotAfter
		rows = append(rows, row)
	}
	return rows
}

// encryptionMesh reads only this node's device, so pairs between two remote nodes are not listed.
func (rt *Router) encryptionMesh(ctx context.Context, nodes []store.Node, now time.Time) []encryptionRow {
	var peers []store.Node
	for _, n := range nodes {
		if n.ID != rt.localNodeID && n.Role != store.NodeRoleClusterAgent {
			peers = append(peers, n)
		}
	}
	if len(peers) == 0 {
		return nil
	}
	healthy := map[string]bool{}
	if rt.mesh != nil {
		st, err := rt.mesh.Status(ctx)
		if err != nil {
			return encUnavailable("mesh")
		}
		for _, p := range st.Peers {
			healthy[p.PublicKey.String()] = p.Healthy(now, meshStaleAfter)
		}
	}
	rows := make([]encryptionRow, 0, len(peers))
	for _, n := range peers {
		var row encryptionRow
		switch {
		case rt.mesh == nil:
			row = encRow(n.ID, encryptionOff, "mesh_off")
		case n.MeshPublicKey != "" && healthy[n.MeshPublicKey]:
			row = encRow(n.ID, encryptionOn, "mesh_handshake")
		default:
			row = encRow(n.ID, encryptionUnknown, "mesh_no_handshake")
		}
		row.Name = n.Name
		rows = append(rows, row)
	}
	return rows
}

func (rt *Router) encryptionDatabases(ctx context.Context, dbs []store.DesiredDatabase) []encryptionRow {
	var rows []encryptionRow
	external := map[string]bool{}
	if rt.externalDatabases != nil {
		list, err := rt.externalDatabases.ListExternalDatabases(ctx)
		if err != nil {
			return encUnavailable("databases")
		}
		for _, d := range list {
			external[d.Name] = true
			if strings.HasPrefix(strings.ToLower(d.TLSMode), "disable") {
				rows = append(rows, encRow(d.Name, encryptionOff, "db_external_plain"))
			} else {
				rows = append(rows, encRow(d.Name, encryptionUnknown, "db_external_configured"))
			}
		}
	}
	certs := rt.databaseTLSStatuses(ctx, dbs)
	for _, d := range dbs {
		if external[d.Name] {
			continue
		}
		switch {
		case !database.ServerTLSEngine(d.Engine):
			rows = append(rows, encRow(d.Name, encryptionOff, "db_no_tls_engine"))
		case certs == nil:
			rows = append(rows, encRow(d.Name, encryptionUnknown, "source_unavailable"))
		default:
			mode := rt.databaseTLSMode(ctx, d.Name)
			switch {
			case !certs[d.Name] || mode == store.DatabaseTLSModeOff:
				rows = append(rows, encRow(d.Name, encryptionOff, "db_tls_off"))
			case mode == store.DatabaseTLSModeOptional:
				rows = append(rows, encRow(d.Name, encryptionUnknown, "db_tls_optional"))
			default:
				rows = append(rows, encRow(d.Name, encryptionUnknown, "db_tls_configured"))
			}
		}
	}
	slices.SortFunc(rows, func(a, b encryptionRow) int { return strings.Compare(a.ID, b.ID) })
	return rows
}

// backupTransport classifies an endpoint; secure means the scheme forces TLS or SSH.
func backupTransport(t store.BackupTarget) (secure bool, code string) {
	e := strings.ToLower(strings.TrimSpace(t.Endpoint))
	switch {
	case strings.HasPrefix(e, store.LocalEndpointScheme):
		return false, "backup_local"
	case strings.HasPrefix(e, store.ShareEndpointScheme):
		return false, "backup_share"
	case strings.HasPrefix(e, store.SFTPEndpointScheme), strings.HasPrefix(e, "https://"),
		strings.HasPrefix(e, store.WebDAVEndpointScheme+"https://"),
		strings.HasPrefix(e, store.AzureEndpointScheme+"https://"), backup.CloudProvider(e) != "", e == "" && t.Provider == store.BackupProviderAWS:
		return true, ""
	case strings.HasPrefix(e, "http://"), strings.HasPrefix(e, store.WebDAVEndpointScheme+"http://"),
		strings.HasPrefix(e, store.AzureEndpointScheme+"http://"):
		return false, "backup_plain"
	}
	return false, "backup_scheme_unknown"
}

func (rt *Router) encryptionBackups(ctx context.Context, dbs []store.DesiredDatabase) []encryptionRow {
	targets, err := rt.backupTargets.ListBackupTargets(ctx)
	if err != nil {
		return encUnavailable("backups")
	}
	if len(targets) == 0 {
		return nil
	}
	newest := map[string]store.BackupHistory{}
	if rt.backupHistory != nil {
		names := make([]string, 0, min(len(dbs), encryptionMaxRows))
		for _, d := range dbs[:min(len(dbs), encryptionMaxRows)] {
			names = append(names, d.Name)
		}
		// A failed read leaves the dump rows unproven.
		byDatabase, herr := rt.recentBackupsByDatabase(ctx, names, encryptionHistoryDepth)
		if herr != nil {
			rt.logger.Warn("api: encryption overview: read backup history failed", slog.String("error", herr.Error()))
		}
		for _, history := range byDatabase {
			for _, h := range history {
				if h.Status == store.BackupStatusSucceeded && h.StartedAt > newest[h.TargetID].StartedAt {
					newest[h.TargetID] = h
				}
			}
		}
	}
	probed := map[string]bool{}
	if rt.backupProtectionStore != nil {
		if list, perr := rt.backupProtectionStore.ListBackupTargetProtection(ctx); perr == nil {
			for _, p := range list {
				probed[p.TargetID] = p.CheckedAt != "" && p.ProbeError == ""
			}
		}
	}
	rows := make([]encryptionRow, 0, 2*len(targets))
	for _, t := range targets {
		last, hasDump := newest[t.ID]
		secure, code := backupTransport(t)
		var transport, contents encryptionRow
		switch {
		case secure && (hasDump || probed[t.ID]):
			transport = encRow(t.ID, encryptionOn, "backup_tls_proven")
		case secure:
			transport = encRow(t.ID, encryptionUnknown, "backup_tls_configured")
		case code == "backup_plain":
			transport = encRow(t.ID, encryptionOff, code)
		default:
			transport = encRow(t.ID, encryptionUnknown, code)
		}
		switch {
		case !t.EncryptDumps:
			contents = encRow(t.ID, encryptionOff, "backup_unsealed")
		case hasDump && strings.Contains(last.Codec, "age"):
			contents = encRow(t.ID, encryptionOn, "backup_sealed")
		default:
			contents = encRow(t.ID, encryptionUnknown, "backup_seal_unproven")
		}
		transport.Name, transport.Aspect = t.Name, "transport"
		contents.Name, contents.Aspect = t.Name, "contents"
		rows = append(rows, transport, contents)
	}
	return rows
}

func (rt *Router) encryptionSecrets() []encryptionRow {
	values := encRow("values", encryptionOn, "secrets_sealed")
	if rt.secrets == nil {
		values = encRow("values", encryptionUnknown, "secrets_unconfigured")
	}
	key := encRow("master_key", encryptionUnknown, "key_unknown")
	if rt.secrets != nil && rt.masterKeyFilePath != "" {
		// Only the wrap marker is inspected; the content is never returned or logged.
		if raw, err := os.ReadFile(rt.masterKeyFilePath); err == nil {
			if secrets.IsWrappedMasterKey(string(raw)) {
				key = encRow("master_key", encryptionOn, "key_wrapped")
			} else {
				key = encRow("master_key", encryptionOff, "key_plain")
			}
		}
	}
	values.Aspect, key.Aspect = "values", "master_key"
	return []encryptionRow{values, key}
}
