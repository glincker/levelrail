package preflight

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"

	"github.com/glincker/levelrail/internal/bindmount"
	"github.com/glincker/levelrail/internal/willitfit"
	"github.com/glincker/levelrail/kit/diskspace"
	"github.com/glincker/levelrail/kit/netguard"
)

func pass(id, name, reason string) Check {
	return Check{ID: id, Name: name, Status: StatusPass, Reason: reason}
}

func fail(id, name, reason, fix string) Check {
	return Check{ID: id, Name: name, Status: StatusFail, Reason: reason, Fix: fix}
}

func warn(id, name, reason, fix string) Check {
	return Check{ID: id, Name: name, Status: StatusWarn, Reason: reason, Fix: fix}
}

var cloudflareRanges = mustPrefixes(
	"173.245.48.0/20", "103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22",
	"141.101.64.0/18", "108.162.192.0/18", "190.93.240.0/20", "188.114.96.0/20",
	"197.234.240.0/22", "198.41.128.0/17", "162.158.0.0/15", "104.16.0.0/13",
	"104.24.0.0/14", "172.64.0.0/13", "131.0.72.0/22",
	"2400:cb00::/32", "2606:4700::/32", "2803:f800::/32", "2405:b500::/32",
	"2405:8100::/32", "2a06:98c0::/29", "2c0f:f248::/32",
)

func mustPrefixes(ss ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(ss))
	for _, s := range ss {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}

func isCloudflare(addr netip.Addr) bool {
	for _, p := range cloudflareRanges {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func checkDomains(ctx context.Context, req Request, env Env) []Check {
	if len(req.Domains) == 0 || env.LookupHost == nil {
		return nil
	}
	var serverIP string
	if env.PublicIP != nil {
		if ip, err := env.PublicIP(ctx); err == nil {
			serverIP = ip
		}
	}
	var out []Check
	for _, d := range req.Domains {
		out = append(out, checkDomain(ctx, d, serverIP, env))
	}
	return out
}

// checkCrossNodeIngress warns when a domain is assigned to an app placed
// off the control plane's own node and the WireGuard mesh cannot carry
// the ingress traffic to it. The DNS-only checkDomains above never catches
// this: it verifies the domain resolves here, not that this server can
// route to the app's node.
func checkCrossNodeIngress(req Request) []Check {
	if len(req.Domains) == 0 || req.IsLocalNode || req.MeshUsable {
		return nil
	}
	why := req.MeshReason
	if why == "" {
		why = "the mesh path to that node is not usable"
	}
	return []Check{warn(
		"cross_node_ingress", "Ingress reachability",
		"this app is placed on a different node than the control plane and its domain(s) cannot be reached until the WireGuard mesh path is up: "+why,
		"levelrail-cli nodes mesh   # fix the mesh path; or: levelrail-cli apps clear-node "+req.Name,
	)}
}

// shownAddrs names only public addresses, so the check cannot be used to read an internal DNS zone.
func shownAddrs(addrs []netip.Addr) string {
	var out []string
	hidden := len(addrs) == 0
	for _, a := range addrs {
		if netguard.IsBlocked(a) {
			hidden = true
			continue
		}
		out = append(out, a.String())
	}
	if hidden {
		out = append(out, "a private address")
	}
	return strings.Join(out, ", ")
}

// errorClass replaces a raw dial error, which can carry resolved internal addresses and ports.
func errorClass(err error) string {
	var netErr net.Error
	switch {
	case errors.Is(err, netguard.ErrBlockedAddress):
		return "it points at an internal address"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "the connection timed out"
	default:
		return "the connection failed"
	}
}

func checkDomain(ctx context.Context, domain, serverIP string, env Env) Check {
	id, name := "dns:"+domain, "DNS for "+domain
	host := strings.TrimPrefix(domain, "*.")
	addrs, err := env.LookupHost(ctx, host)
	if err != nil || len(addrs) == 0 {
		return warn(id, name, "the domain does not resolve yet",
			"Create an A record for "+domain+pointTo(serverIP)+", then wait for DNS to propagate. TLS issuance fails until it resolves.")
	}
	var parsed []netip.Addr
	for _, a := range addrs {
		if p, perr := netip.ParseAddr(a); perr == nil {
			parsed = append(parsed, p.Unmap())
		}
	}
	shown := shownAddrs(parsed)
	proxied := false
	for _, a := range parsed {
		if isCloudflare(a) {
			proxied = true
		}
	}
	if proxied {
		return warn(id, name, "the domain resolves to Cloudflare, so it is proxied (orange cloud) and the real server IP is hidden",
			"This works if Cloudflare SSL mode is Full (strict) and the origin certificate is trusted. If certificate issuance fails, switch the record to DNS only (grey cloud) until the certificate is issued.")
	}
	if serverIP == "" {
		return warn(id, name, "the domain resolves to "+shown+" but this server's public IP could not be detected to compare",
			"Confirm the record points at this server.")
	}
	want, perr := netip.ParseAddr(serverIP)
	for _, a := range parsed {
		if perr == nil && a == want.Unmap() {
			return pass(id, name, "resolves to this server ("+serverIP+")")
		}
	}
	return fail(id, name, "the domain resolves to "+shown+" but this server's public IP is "+serverIP,
		"Point the A record for "+domain+" at "+serverIP+" and remove stale records, otherwise certificate issuance fails.")
}

func pointTo(ip string) string {
	if ip == "" {
		return " pointing at this server"
	}
	return " pointing at " + ip
}

func checkHostPort(ctx context.Context, req Request, env Env) []Check {
	if req.HostPort <= 0 || env.HostPortHolder == nil {
		return nil
	}
	id, name := "host_port", fmt.Sprintf("Host port %d", req.HostPort)
	holder, inUse, err := env.HostPortHolder(ctx, req.NodeID, req.HostPort)
	if err != nil {
		return []Check{warn(id, name, "could not verify whether the port is free: "+err.Error(), "")}
	}
	if inUse {
		who := "another process"
		if holder != "" {
			who = holder
		}
		return []Check{fail(id, name, fmt.Sprintf("port %d on the target node is already in use by %s", req.HostPort, who),
			"Pick a different host port, or leave it unpinned so one is assigned automatically.")}
	}
	return []Check{pass(id, name, "free on the target node")}
}

// checkImageAndDisk drops the free-space estimate on a blocked node, so it cannot pass beside the refusal.
func checkImageAndDisk(ctx context.Context, req Request, env Env) []Check {
	var out []Check
	var blocked string
	if env.NodeBlocked != nil {
		blocked = env.NodeBlocked(ctx, req.NodeID)
	}
	if blocked != "" {
		out = append(out, fail("capacity", "Node capacity", env.hostDetail("this node is out of room ("+blocked+"): new builds and deploys are refused",
			"this node is out of room: new builds and deploys are refused"),
			"Free space or memory on the node, or place the app on another node."))
	}
	if req.Image == "" {
		return out
	}
	var size int64
	if env.Image != nil {
		id, name := "image", "Image "+req.Image
		info, err := env.Image.Inspect(ctx, req.Image)
		switch {
		case err == nil:
			size = info.SizeBytes
			found := pass(id, name, "the registry has this image"+sizeNote(size))
			found.ImagePorts = info.ExposedPorts
			out = append(out, found)
		case errors.Is(err, ErrImageNotFound):
			out = append(out, fail(id, name, "the registry reports no such image or tag",
				"Check the name and tag for typos, and that the tag was pushed."))
		case errors.Is(err, ErrImageUnauthorized):
			denied := warn(id, name, "the registry needs credentials to read this image (or the name is wrong)",
				"Add a registry credential for this registry before deploying a private image.")
			denied.RegistryHost = loginHost(req.Image)
			out = append(out, denied)
		case errors.Is(err, ErrImageRateLimited):
			limited := warn(id, name, "the registry is rate limiting anonymous pulls",
				"Add registry credentials so pulls are authenticated, or retry later.")
			limited.RegistryHost = loginHost(req.Image)
			out = append(out, limited)
		default:
			out = append(out, warn(id, name, "could not reach the registry: "+errorClass(err), "Check the node's outbound network access."))
		}
	}
	if env.FreeDisk != nil && blocked == "" {
		out = append(out, diskCheck(ctx, req, env, size))
	}
	return out
}

func (e Env) hostDetail(detailed, plain string) string {
	if e.HideHostNumbers {
		return plain
	}
	return detailed
}

func sizeNote(size int64) string {
	if size <= 0 {
		return ""
	}
	return " (" + diskspace.HumanBytes(size) + " compressed)"
}

func diskCheck(ctx context.Context, req Request, env Env, imageSize int64) Check {
	id, name := "disk", "Disk space"
	free, err := env.FreeDisk(ctx, req.NodeID)
	if err != nil {
		return warn(id, name, "could not read free disk space: "+err.Error(), "")
	}
	if imageSize > 0 {
		need := int64(float64(imageSize) * env.Limits.DiskFactor)
		if free < need {
			return fail(id, name, env.hostDetail(fmt.Sprintf("%s free but the image needs about %s once pulled and extracted", diskspace.HumanBytes(free), diskspace.HumanBytes(need)),
				fmt.Sprintf("the image needs about %s once pulled and extracted, more than the node has free", diskspace.HumanBytes(need))),
				"Free space on the node with the janitor or cleanup center, which keeps rollback images, or add disk.")
		}
	}
	if free < env.Limits.MinFreeDisk {
		return warn(id, name, env.hostDetail(fmt.Sprintf("only %s free on the node", diskspace.HumanBytes(free)), "free space on the node is low"),
			"Prune unused images and build cache, or add disk, before it runs out mid deploy.")
	}
	return pass(id, name, env.hostDetail(diskspace.HumanBytes(free)+" free", "enough free space on the node"))
}

func checkMemory(ctx context.Context, req Request, env Env) []Check {
	if req.MemoryBytes <= 0 {
		return nil
	}
	id, name := "memory", "Memory limit"
	if req.MemoryBytes < env.Limits.MinMemoryBytes {
		return []Check{warn(id, name, fmt.Sprintf("the %s limit is below the recommended minimum of %s",
			diskspace.HumanBytes(req.MemoryBytes), diskspace.HumanBytes(env.Limits.MinMemoryBytes)),
			"Most runtimes need more than this to start. Raise the memory limit.")}
	}
	if env.Memory == nil {
		return []Check{pass(id, name, diskspace.HumanBytes(req.MemoryBytes)+" limit")}
	}
	total, avail, err := env.Memory(ctx, req.NodeID)
	if err != nil {
		return []Check{pass(id, name, diskspace.HumanBytes(req.MemoryBytes)+" limit (node memory unknown)")}
	}
	if total > 0 && req.MemoryBytes > total {
		return []Check{fail(id, name, env.hostDetail(fmt.Sprintf("the %s limit is more than the node's total %s", diskspace.HumanBytes(req.MemoryBytes), diskspace.HumanBytes(total)),
			fmt.Sprintf("the %s limit is more than the node's total memory", diskspace.HumanBytes(req.MemoryBytes))),
			"Lower the memory limit or place the app on a larger node.")}
	}
	if avail > 0 && req.MemoryBytes > avail {
		return []Check{warn(id, name, env.hostDetail(fmt.Sprintf("the %s limit is more than the %s currently free on the node", diskspace.HumanBytes(req.MemoryBytes), diskspace.HumanBytes(avail)),
			fmt.Sprintf("the %s limit is more than the memory currently free on the node", diskspace.HumanBytes(req.MemoryBytes))),
			"Other apps are using the memory. Expect OOM kills unless you free memory or use a larger node.")}
	}
	return []Check{pass(id, name, diskspace.HumanBytes(req.MemoryBytes)+" limit fits on the node")}
}

// checkServerFit counts every replica against what other apps already hold. It only ever warns.
func checkServerFit(ctx context.Context, req Request, env Env) []Check {
	if env.ServerFit == nil || (req.MemoryBytes <= 0 && req.NanoCPUs <= 0) {
		return nil
	}
	id, name := "server_fit", "Server capacity"
	server, err := env.ServerFit(ctx, req.NodeID)
	if err != nil {
		return []Check{pass(id, name, "not checked, the server's committed limits could not be read")}
	}
	app := req.Name
	if app == "" {
		app = "this app"
	}
	res := willitfit.Check(server, []willitfit.Service{{
		Name: app, Replicas: req.Replicas, MemoryLimitBytes: req.MemoryBytes, CPULimitMilli: req.NanoCPUs / 1_000_000,
	}}, env.FitThresholds)
	var details []string
	over := false
	for _, d := range []struct {
		label string
		dim   willitfit.Dimension
	}{{"memory", res.Memory}, {"CPU", res.CPU}} {
		if d.dim.Verdict == willitfit.Tight || d.dim.Verdict == willitfit.DoesNotFit {
			over = over || d.dim.Verdict == willitfit.DoesNotFit
			details = append(details, d.label+": "+d.dim.Message)
		}
	}
	const fix = "Lower the limits or replicas, free capacity, or use a larger server."
	if len(details) > 0 {
		plain := "the server would be close to full with all replicas"
		if over {
			plain = "all replicas do not fit beside what the server already holds"
		}
		return []Check{warn(id, name, env.hostDetail(strings.Join(details, "; "), plain), fix)}
	}
	if res.Memory.Verdict == willitfit.Unknown {
		return []Check{pass(id, name, env.hostDetail("memory fit not verified: "+res.Memory.Message, "memory fit could not be verified"))}
	}
	return []Check{pass(id, name, env.hostDetail("memory: "+res.Memory.Message, "all replicas fit on the server"))}
}

func checkGit(ctx context.Context, req Request, env Env) []Check {
	if req.GitURL == "" || env.Git == nil {
		return nil
	}
	id, name := "git", "Git source"
	err := env.Git.Check(ctx, req.GitURL, req.GitBranch)
	switch {
	case err == nil:
		return []Check{pass(id, name, "repository is reachable"+branchNote(req.GitBranch))}
	case errors.Is(err, ErrGitBranchMissing):
		return []Check{fail(id, name, fmt.Sprintf("the repository has no branch %q", req.GitBranch), "Pick an existing branch.")}
	case errors.Is(err, ErrGitAuth):
		return []Check{warn(id, name, "the repository is not readable anonymously (private, or the URL is wrong)",
			"Connect a git provider or add a deploy key so deploys can clone it.")}
	case errors.Is(err, ErrGitUnverifiable):
		return []Check{warn(id, name, "this URL scheme cannot be checked from here", "")}
	default:
		return []Check{fail(id, name, "could not reach the repository: "+errorClass(err), "Check the URL and the host's network access.")}
	}
}

func branchNote(branch string) string {
	if branch == "" {
		return ""
	}
	return " and branch " + branch + " exists"
}

func checkEnv(req Request) []Check {
	if len(req.RequiredEnv) == 0 {
		return nil
	}
	have := make(map[string]bool, len(req.EnvKeys))
	for _, k := range req.EnvKeys {
		have[k] = true
	}
	var missing []string
	for _, k := range req.RequiredEnv {
		if !have[k] {
			missing = append(missing, k)
		}
	}
	id, name := "env", "Required environment variables"
	if len(missing) > 0 {
		return []Check{fail(id, name, "not set: "+strings.Join(missing, ", "), "Set these variables (as env or secrets) before deploying.")}
	}
	return []Check{pass(id, name, "all required variables are set")}
}

func checkMounts(req Request) []Check {
	if len(req.BindMounts) == 0 && len(req.VolumePaths) == 0 {
		return nil
	}
	id, name := "mounts", "Volumes and bind mounts"
	for _, p := range req.BindMounts {
		if err := bindmount.ValidateHostPath(p); err != nil {
			return []Check{fail(id, name, err.Error(), "Use an absolute host path outside protected system directories.")}
		}
	}
	for _, p := range req.VolumePaths {
		if !strings.HasPrefix(p, "/") {
			return []Check{fail(id, name, fmt.Sprintf("volume mount path %q must be absolute", p), "Use an absolute path inside the container.")}
		}
	}
	return []Check{pass(id, name, "mount paths are valid")}
}

func checkGPU(ctx context.Context, req Request, env Env) []Check {
	if !req.GPU || env.GPUFit == nil {
		return nil
	}
	id, name := "gpu", "GPU"
	if err := env.GPUFit(ctx, req.NodeID); err != nil {
		return []Check{fail(id, name, err.Error(), "Place the app on a node with a free GPU, or remove the GPU request.")}
	}
	return []Check{pass(id, name, "a GPU is available on the target node")}
}
