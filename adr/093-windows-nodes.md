# ADR 093: Windows hosts as nodes, Linux containers through Docker Desktop or WSL2

Status: Accepted (owner, 2026-11-30): the native Windows agent, not the WSL2 distro. Slices 1 to 3 (readiness) shipped on release/v1.6.0; slice 4 (docker guard on Windows) is done; slices 5 to 10 are open.

## Context

### Problem

1. `docs/roadmap.md` lists "Windows or non-Linux nodes" as out of scope, but macOS hosts already run node agents (CI cross-compiles `cmd/levelrail-agent` for darwin for that reason, ADR 070). The non-goal is out of date for macOS and untested for Windows.
2. Many self-hosters have a spare Windows desktop with Docker Desktop. Today that machine can run the CLI (`install-cli.ps1`) but cannot join a cluster.
3. The owner now has a real Windows 11 machine to build and test on (ADR 070 noted none was available).

### What exists (read on `origin/release/v1.6.0`, 2026-11-30)

- `GOOS=windows go build ./cmd/levelrail-agent` succeeds (built natively on Windows 11, 15 s). No file in `cmd/levelrail-agent` or `internal/agent` is OS-specific, and most OS-specific dependencies have `!windows` or `_other.go` partners. The exception that matters is the docker guard (`internal/dockerguard`), which only proxies a `unix://` upstream.
- Docker: `internal/docker/client.go` starts from `dockerclient.FromEnv`, so `DOCKER_HOST` and the SDK's Windows default (`npipe:////./pipe/docker_engine`) work. Runtime detection (`internal/docker/rootless.go`) only knows Unix sockets, so on Windows it reports `unix:///var/run/docker.sock` and an unknown engine.
- Telemetry: host memory reads `/proc/meminfo` or macOS sysctl and returns `ErrHostMemoryUnsupported` elsewhere. `hostdisk_windows.go` returns an error.
- Mesh: wireguard-go and wintun are already dependencies, but `SystemProbe.Privileged()` returns false on Windows (`internal/network/detect.go`) and no link configurator exists for Windows (`cmd/levelrail-agent/mesh.go`, `internal/network/link.go`). The mesh is opt-in (`APP_MESH_ENABLED`) and a setup failure does not stop the agent.
- Install: `install.sh` is Linux and systemd only. There is no Windows service code (`golang.org/x/sys/windows/svc`), although agent self-update already calls `Restart-Service` on Windows.
- CI cross-compiles the agent for darwin only. Release ships Windows assets for the CLI only.

## Decision

Support Windows 10 and 11 hosts as nodes that run **Linux containers** through Docker Desktop (WSL2 backend) or Docker Engine inside WSL2. Native Windows containers stay out of scope.

### Phase 1: readiness (no product surface, owner approved)

Small changes that keep the Windows build honest and make the agent report correct facts, useful even if phase 2 never ships:
1. CI cross-compiles `cmd/levelrail-agent` for `windows/amd64` and `windows/arm64`, next to the darwin step, so a Linux-only import fails in CI. A cross-compile runs no tests; the Windows-only tests run on the owner's machine until a Windows test job exists.
2. Docker runtime detection on Windows reports `npipe:////./pipe/docker_engine`, the pipe the SDK default actually dials, and classifies the Docker Desktop and Podman machine pipes when they come from `DOCKER_HOST` or `APP_CONTAINER_RUNTIME_SOCKET`. The report must always name the pipe that is dialed. Gated on `goos == "windows"`, so a Linux control plane and Linux nodes are unchanged.
3. Host memory and disk on Windows through `GlobalMemoryStatusEx` and `GetDiskFreeSpaceEx` (kernel32 and `golang.org/x/sys/windows`, already a dependency). These are host facts for display and doctor checks, not placement capacity (see the VM boundary below).

**The docker guard is off on Windows.** The agent reaches Docker through the docker guard proxy (`cmd/levelrail-agent/main.go`), and the guard only accepts a `unix://` upstream (`internal/dockerguard/server.go`). On Windows it therefore turns off: with `APP_DOCKER_GUARD` unset the agent warns and dials the engine directly, and with it set to `enforce` the agent refuses to start. Phase 1 states this in the node's runtime report; phase 2 must add an npipe upstream to the guard before Windows nodes are supported, because a template with a `docker_api` grant would otherwise reach the raw engine.

### Phase 2: a supported Windows node (needs this ADR accepted)

4. **Docker guard over npipe.** Done. Upstream: the guard dials Docker Desktop's named pipe (`internal/dockerguard/upstream_windows.go`). Listen side: the guard socket stays a unix socket (Windows 10 and later support them), in a folder whose DACL is replaced with a protected one for SYSTEM, Administrators and the agent's user, because Windows reports every folder as 0777 and `os.Chmod` sets no ACL (`owner_windows.go`). Container profile sockets still cannot cross into the Docker Desktop VM, so `docker_api` grants stay unsupported on Windows nodes.
5. **Service and identity.** `levelrail-agent service install|uninstall|start|stop` using `golang.org/x/sys/windows/svc` and `svc/mgr`, with recovery actions. A service's working directory is System32, so the identity path (relative today, `main.go`) moves to `%ProgramData%\Levelrail\agent\`. `Chmod(0o600)` protects nothing on Windows: the identity file and the mesh key get an explicit DACL (SYSTEM and Administrators) at create time. Verify that the directory fsync after the identity rename does not fail with access denied, which would spend the join token. LocalSystem is needed to create the wintun adapter and open the Docker pipe; it is acceptable only with the guard running (item 4).
6. **Self-update.** Windows cannot rename over a running `.exe`, so today the swap fails and the update never lands (`internal/agentupdate`). On Windows the running exe is renamed aside first, the new one moved in, and the old one removed on the next start.
7. **Mesh.** A Windows privilege check (elevated token instead of euid) and a link configurator for the wintun adapter: address, MTU, up and routes. x/sys/windows has no wrappers for the unicast address and route calls, so this needs `golang.zx2c4.com/wireguard/windows/tunnel/winipcfg` (a new go.mod entry, owner approval) or hand-written IP Helper syscalls. `wintun.dll` is not embedded and ships next to the exe. The adapter gets a stable GUID so Windows does not file it as a Public network, and the installer adds Defender Firewall rules for the WireGuard UDP port and mesh traffic. Container IPs live inside the Docker Desktop VM, so the mesh reaches only published ports on a Windows node. Firewall enforcement (ADR 086) stays Linux only.
8. **Capacity and volumes.** Placement reads the engine's `/info` memory and CPU (the WSL2 VM, by default about half of host RAM), not host memory. Volume file operations use mountpoints inside the VM (`internal/agent` volume files) and are disabled on Windows nodes until they go through the engine.
9. **Installer, release and UI.** `install-agent.ps1` (download, checksum and signature like `install-cli.ps1`, service, firewall rules, join command; Docker Desktop with WSL2 is a checked prerequisite). Windows agent assets plus `wintun.dll` in `release.yml`. The node page and `lrail nodes get` show the OS, the runtime and what a Windows node lacks.
10. **Sleep and resume.** A desktop that sleeps drops the agent session, and the reconciler may move its apps. Windows nodes default to a longer offline grace period, and the installer warns when the power plan allows sleep.

### What a Windows node cannot do, stated plainly

- No native Windows containers. Linux images only, run in the Docker Desktop VM.
- No host-level network enforcement (ADR 086) or cgroup build limits.
- Bind mounts go through the Docker Desktop file sharing layer and are slower than on Linux.
- Docker Desktop's license applies to larger companies; Docker Engine inside WSL2 avoids it but is a manual setup.

## Alternatives

1. **ADR 070's dedicated WSL2 distro running the Linux agent, kept alive by a small Windows service.** The strongest alternative: it keeps the docker guard, cgroups and network enforcement, because the agent stays a Linux binary. It loses on boot persistence (the distro must start before the agent and survive WSL shutdowns), needs a distro lifecycle (create, update, remove), and still needs a Windows service. Not chosen (owner, 2026-11-30): it stays the documented fallback for anyone who needs network enforcement on a Windows host.
2. **Document "run the agent inside WSL2" and nothing else.** Cheapest, but it loses at every reboot and gives no host identity. Kept as the documented fallback.
3. **Native Windows containers.** Different images, networking and isolation model; large effort for a small audience. Rejected.

## Testing plan

- Phase 1: unit tests for npipe classification (`TestDetectRuntimeSocketWindowsDefault`, `TestKindFromPathWindowsPipes`, run on every OS since they take goos as input) and for the Windows memory and disk readers (Windows build tag, run on the owner's Windows machine; CI only cross-compiles them).
- Phase 2, on a real Windows 11 host: service install and restart; join to a real control plane, one deploy, logs and rollback; reboot with the agent starting before Docker Desktop; sleep and resume; the self-update swap; the adapter's firewall profile; the directory fsync after the identity rename; the Docker pipe ACL as LocalSystem; mesh ping between a Linux node and the Windows node.

## Slices

1. CI: Windows agent cross-compile step. File: `.github/workflows/ci.yml`.
2. Docker: Windows default and pipe classification, report matches the dial. Files: `internal/docker/rootless.go` and its test.
3. Telemetry: Windows memory and disk. Files: `internal/telemetry/hostmemory_windows.go` (new), `hostmemory_other.go` (build tag to `!darwin && !windows`), `hostdisk_windows.go`, tests.
4. to 10.: phase 2 as above, one slice each, after this ADR is accepted and the native agent versus WSL2 distro question is decided.

## Roadmap change

When accepted: replace "Windows or non-Linux nodes" in `docs/roadmap.md` Out of scope with "Native Windows containers", and link this ADR.
