package iac

// CoverageStatus tells whether a product feature can be written in files.
type CoverageStatus string

// Coverage statuses of a matrix row.
const (
	CoverageInFiles CoverageStatus = "in_files"
	CoverageNotYet  CoverageStatus = "not_in_files_yet"
)

// CoverageRow is one feature of a kind. A not-yet row names the rejection a
// user sees when they try it; Probe is a minimal document that triggers it.
type CoverageRow struct {
	Kind    Kind
	Feature string
	Status  CoverageStatus
	// Code is the frozen machine code of the rejection, empty when the
	// rejection is a plain builder message identified by Reason.
	Code string
	// Reason is the rejection text a user sees (a substring of it).
	Reason string
	Probe  string
}

const (
	probeApp  = "version: 1\nkind: App\nmetadata: {name: a}\nspec:\n  service:\n    build: {type: image, image: x}\n    port: 80\n"
	unknownFn = "unknown field"
)

func appProbe(extra string) string { return probeApp + extra }

// coverageMatrix lists what each kind expresses and what the dashboard does
// that files cannot yet. Not-yet rows mirror the builder and schema
// rejections, so a claim here is also pinned by a probe in the test.
var coverageMatrix = []CoverageRow{
	{Kind: KindProject, Feature: "name and shared env", Status: CoverageInFiles},
	{Kind: KindEnvironment, Feature: "project, protected flag and env", Status: CoverageInFiles},
	{Kind: KindTag, Feature: "tag name", Status: CoverageInFiles},
	{Kind: KindCloudAccount, Feature: "cloud account (beta, off by default)", Status: CoverageNotYet, Code: CodeUnavailable, Reason: "cloud provisioning is not enabled", Probe: cloudAccountDoc},
	{Kind: KindCloudNetwork, Feature: "cloud network (beta, off by default)", Status: CoverageNotYet, Code: CodeUnavailable, Reason: "cloud provisioning is not enabled", Probe: cloudNetworkDoc},
	{Kind: KindCloudInstance, Feature: "cloud instance (beta, off by default)", Status: CoverageNotYet, Code: CodeUnavailable, Reason: "cloud provisioning is not enabled", Probe: cloudInstanceDoc},
	{Kind: KindCloudBucket, Feature: "cloud bucket (beta, off by default)", Status: CoverageNotYet, Code: CodeUnavailable, Reason: "cloud provisioning is not enabled", Probe: cloudBucketDoc},
	{Kind: KindNode, Feature: "labels and taints", Status: CoverageInFiles},
	{Kind: KindConnectionProfile, Feature: "connection profiles: host, port, pinned host key, labels, provider reference and credential name (beta, create and update only)", Status: CoverageInFiles},
	{Kind: KindNotificationChannel, Feature: "notification channels: type, project, message template and notice flags; URL and signing secret by secret reference (beta, create and update only)", Status: CoverageInFiles},
	{Kind: KindBackupTarget, Feature: "backup targets: provider, endpoint, region and bucket; keys by secret reference or a saved connection (beta, create and update only)", Status: CoverageInFiles},
	{Kind: KindDNSZone, Feature: "DNS zones: the zone at a connected provider and its record sets (beta, create and update only)", Status: CoverageInFiles},
	{Kind: KindSetting, Feature: "saved runtime settings (non-sensitive)", Status: CoverageInFiles},
	{Kind: KindDatabase, Feature: "engine, version, project, pooler and backup schedules", Status: CoverageInFiles},
	{Kind: KindDatabase, Feature: "database placement on a node, at creation", Status: CoverageInFiles},
	{Kind: KindApp, Feature: "image builds, env, ports, health, resources, replicas, rollout, files, jobs, volumes, placement, internal dns names", Status: CoverageInFiles},
	{Kind: KindApp, Feature: "git-source builds: repository, branch, git connection by name, build type, app directory, watch paths, trigger, previews and CI gate", Status: CoverageInFiles},
	{Kind: KindApp, Feature: "build arguments and build secrets of a git-source build", Status: CoverageNotYet, Reason: "build arguments are not stored for a connected repository",
		Probe: "version: 1\nkind: App\nmetadata: {name: a}\nspec:\n  source: {repository: \"https://github.com/acme/shop\"}\n  service:\n    build: {type: dockerfile, args: {A: b}}\n    port: 80\n"},
	{Kind: KindApp, Feature: "egress policies", Status: CoverageInFiles},
	{Kind: KindApp, Feature: "compose reference (beta, off by default)", Status: CoverageNotYet, Code: CodeUnavailable, Reason: "compose references are not enabled",
		Probe: "version: 1\nkind: App\nmetadata: {name: a}\nspec:\n  compose:\n    path: compose/a.yaml\n"},
	{Kind: KindApp, Feature: "GPU requests", Status: CoverageInFiles},
	{Kind: KindApp, Feature: "registry credential reference (the credential itself is created outside the files)", Status: CoverageInFiles},
	{Kind: KindApp, Feature: "vault env references", Status: CoverageInFiles},
	{Kind: KindApp, Feature: "host-path volumes", Status: CoverageNotYet, Reason: "named volumes only",
		Probe: appProbe("    volumes: [{hostPath: /srv/data, path: /data}]\n")},
	{Kind: KindApp, Feature: "pre-deploy snapshot policy", Status: CoverageInFiles},
	{Kind: KindDomain, Feature: "hostname attached to an app", Status: CoverageInFiles},
	{Kind: KindDomain, Feature: "certificate source: automatic, or your own pair by secret reference", Status: CoverageInFiles},
	{Kind: KindDomain, Feature: "minimum TLS version per domain", Status: CoverageNotYet, Code: CodeSchemaUnknownField, Reason: unknownFn,
		Probe: "version: 1\nkind: Domain\nmetadata: {name: a.example.com}\nspec: {app: web, tls: {mode: auto, minVersion: \"1.3\"}}\n"},
	{Kind: KindDomain, Feature: "sign-in gate, basic auth, firewall, rate limits, abuse protection and country rules", Status: CoverageInFiles},
	{Kind: KindDomain, Feature: "whole domain redirect, force https, trailing slash and lowercase host", Status: CoverageInFiles},
	{Kind: KindDomain, Feature: "request and response headers, security preset and CORS", Status: CoverageInFiles},
	{Kind: KindDomain, Feature: "path routes to apps of the same project, external addresses and redirects", Status: CoverageInFiles},
	{Kind: KindDomain, Feature: "request limits, proxy tuning, edge cache, error pages and search engine visibility", Status: CoverageInFiles},
	{Kind: KindLoadBalancer, Feature: "backends and balancing (beta)", Status: CoverageInFiles},
	{Kind: KindPipeline, Feature: "pipeline definition (beta)", Status: CoverageInFiles},
	{Kind: KindAlertRule, Feature: "threshold rules (beta)", Status: CoverageInFiles},
	{Kind: KindCronJob, Feature: "scheduled commands of an app: schedule, timezone, retries, catch-up, limits (beta)", Status: CoverageInFiles},
	{Kind: KindCronJob, Feature: "http jobs: a request to a path on the app, headers by secret reference (beta)", Status: CoverageInFiles},
	{Kind: KindProxyIntegration, Feature: "managed reverse proxy: provider, directory, entrypoints, nginx container and certificate directory, with drift of the generated files (beta)", Status: CoverageInFiles},
	{Kind: KindMonitor, Feature: "uptime monitors: type, target, interval and expectations; header values by secret reference (beta, create and update only)", Status: CoverageInFiles},
	{Kind: KindLogDrain, Feature: "app log drains: type, target and index; header and token by secret reference (beta, never removed)", Status: CoverageInFiles},
	{Kind: KindExportDestination, Feature: "export destinations: type, endpoint, apps and options; keys by secret reference (beta, create and update only)", Status: CoverageInFiles},
}

// CoverageMatrix returns a copy of the matrix, ordered by kind then row.
func CoverageMatrix() []CoverageRow {
	out := make([]CoverageRow, len(coverageMatrix))
	copy(out, coverageMatrix)
	return out
}
