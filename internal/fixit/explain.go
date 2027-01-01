package fixit

import (
	"sort"

	"github.com/glincker/levelrail/internal/brand"
)

// Explanation is the fixed plain-language text for one doctor check. It is a
// lookup table, not generated text, so it works offline and never changes
// between runs.
type Explanation struct {
	ID    string `json:"id"`
	Plain string `json:"plain"`
	Why   string `json:"why"`
	// Next names the dashboard button or guided step first; a CLI command is only ever secondary.
	Next string `json:"next"`
	// FixID is the typed fix registered for the check, empty when there is none.
	FixID string `json:"fix_id,omitempty"`
	Kind  Kind   `json:"kind"`
}

// Explain returns the explanation for a check id.
func Explain(id string) (Explanation, bool) {
	e, ok := explainTable[id]
	return e, ok
}

// ExplainIDs lists every check id that has an explanation, sorted.
func ExplainIDs() []string {
	ids := make([]string, 0, len(explainTable))
	for id := range explainTable {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func ex(id, plain, why, next, fixID string, kind Kind) Explanation {
	return Explanation{ID: id, Plain: plain, Why: why, Next: next, FixID: fixID, Kind: kind}
}

const nextFixButton = "Press Fix on this check in Doctor. "

// Hints name the branded client command, so a rename does not leave stale ones.
var (
	cli        = brand.DefaultClientCommand()
	nextCLIFix = "From a terminal, " + cli + " doctor --fix --apply does the same."
)

var explainTable = buildExplainTable()

func buildExplainTable() map[string]Explanation {
	list := []Explanation{
		// Runtime
		ex("data_dir_access", "Other users on this host can get into the data directory.", "It holds the database and keys, so only the service account should read it.",
			"Press Re-check on this check after removing access for other users. From a terminal, chmod o-rwx on the data directory does it.", "", KindManual),
		ex("docker", "The container engine is not answering.", "Nothing can build, deploy or restart until it answers.",
			"Start the engine on the host, then press Re-check on this check. From a terminal, systemctl start docker works on most Linux hosts.", "", KindManual),
		ex("backup_retention", "Some scheduled backups are kept forever.", "Old backups pile up until the destination or disk fills.",
			"Set a retention rule on each listed database, or set backup.default_retention_hours in runtime settings. Nothing is deleted right away.", "", KindManual),
		ex("fd_headroom", "The control plane or Docker is close to its open file limit.", "Past the limit, new connections and containers start failing.",
			"Raise the limit with a systemd drop-in, using the command shown in the check.", "", KindManual),
		ex("host_readiness", "A host kernel setting or the operating system release is below what heavy apps need.", "Search engines fail to start and file sync apps stop seeing changes.",
			nextFixButton+"It raises only low kernel limits on the main server and shows the undo steps. Otherwise follow the command shown in the check.", "host.sysctl.raise", KindAuto),
		ex("host_overcommit", "The kernel is set to refuse memory overcommit that Redis needs.", "Saving to disk and replication can fail when memory is low.",
			nextFixButton+"It sets vm.overcommit_memory to 1 on the main server and shows the undo step. Otherwise follow the command shown in the check.", "host.overcommit.enable", KindAuto),
		ex("restore_points_disk", "Upgrade restore points use a large share of the data disk.", "A full disk stops builds, backups and the control plane.",
			"Lower updates.restore_points_keep or updates.restore_points_max_mb in runtime settings.", "", KindManual),
		ex("tls_min_version_low", "The minimum TLS version is below 1.2.", "Older versions have known weaknesses.",
			"Press Fix on this check to raise the minimum to TLS 1.2.", "settings.ingress.tls_min_version", KindAuto),
		ex("docker_version", "The container engine is older than the oldest version this release is tested with.", "Old engines miss features builds and networks rely on.",
			"Upgrade the engine through your package manager, then press Re-check. The Docker docs list the supported install steps.", "", KindManual),
		ex("runtime_cve", "The container runtime has a published escape flaw, or its version cannot be judged.", "A hostile image or container could reach the host.",
			"Open the check details, run the command shown there on that server, confirm the version with runc --version, then press Re-check.", "", KindManual),
		ex("docker_live_restore", "Docker live-restore is off, so a Docker restart or upgrade stops every container on this host.", "Apps go down until the control plane starts them again.",
			"Set \"live-restore\": true in /etc/docker/daemon.json, then run systemctl reload docker. Levelrail never edits that file for you.", "", KindManual),
		ex("install_state", "This install is not in a normal released state.", "An unusual build or half finished upgrade can behave differently from what the docs describe.",
			"Open Settings, then Updates, and move to the latest release. From a terminal, "+cli+" update does the same.", "", KindGuided),
		ex("env_dual_copy", "An app has the same key as a plain variable and as a secret.", "The two values can drift apart, and an edit to one is silently ignored.",
			nextFixButton+"It lists each app and key, then removes only the plain copy, so the secret stays. From a terminal, "+cli+" env unset <app> <KEY> does the same.", "apps.env.dual_copy.remove", KindAuto),
		ex("secret_refs", "An app points at a secret reference that is denied, missing or unreachable.", "The next deploy of that app cannot read the value and may fail or start without it.",
			"Open Settings, then Secret connections, test the named connection, and fix its credentials, allow list or the path in the reference. Only the state is shown, never a value.", "", KindManual),
		ex("container_runtime", "The container runtime is running with reduced support on this host.", "Some isolation or networking features may be missing.",
			"Open the check details to see what is missing, then follow the guided step. Nothing needs fixing if you accept the limits.", "", KindGuided),
		ex("docker_guard", "The engine socket guard is not enforcing yet.", "Without it a compromised container could talk to the engine directly.",
			"Open Settings, then Security, and switch the guard from audit to enforce once the audit log looks clean.", "", KindGuided),
		ex("docker_guard_high_risk", "A caller asked the engine for host-level power while the guard was only auditing.", "Enforce mode would have blocked it, and something may already hold that power.",
			"Open Settings, then Security, review the flagged rules in the issue list, then switch the guard to enforce.", "", KindGuided),
		ex("docker_privilege", "The engine is running with more privilege than needed.", "A bug in a container is easier to turn into host access.",
			"Open the check details for the setting to change, apply it on the host, then press Re-check.", "", KindGuided),
		ex("container_hardening", "Containers are not started with the hardened defaults.", "Dropped capabilities limit what a compromised container can do.",
			"Press Fix on this check to see the guided step. The policy lives in the service environment, so it is changed on the host.", "hardening.container.enforce", KindGuided),
		ex("network_pool", "The pool of private networks for apps is nearly full or holds unused networks.", "When it runs out, new apps fail to start.",
			nextFixButton+"It removes only networks no container uses. "+nextCLIFix, "docker.network_pool.prune", KindAuto),
		ex("docker_orphans", "There are containers, images or volumes no app owns.", "They use disk and can hold old data.",
			nextFixButton+"It shows what would go before anything is removed. "+nextCLIFix, "docker.orphans.prune", KindAuto),
		ex("after_restore", "The database was restored from a backup and nobody has reviewed the containers it does not know.", "Clean up of leftovers stays off until then, so disk use can grow.",
			"Open Settings, then Containers, and keep or remove each listed container, then close the review. From a terminal, "+cli+" containers after-restore list shows the same.", "", KindGuided),
		ex("app_volume_owners", "An app volume holds data of an earlier app that had the same name, or belongs to another app instance.", "A new app of that name must not read the old data.",
			"Check the data on the volume. Nothing is deleted for you: remove it from Storage when it is not needed, or pick another app name.", "", KindManual),
		ex("database_crash_loop", "A database container keeps exiting right after it starts.", "Apps that use it cannot connect, and it was never really running.",
			"Open the database logs. If the data directory was written by another major version, change the version in Settings to match the data, then press Re-check.", "", KindManual),

		// Host
		ex("domain_defaults", "The dashboard address or the domain for new apps still points at an IP style hostname.", "Links and certificates are less reliable than with the domain you already use.",
			nextFixButton+"It lists the changes before anything is applied. "+nextCLIFix, "settings.domains.detected", KindAuto),
		ex("disk_space", "The disk that holds your data is nearly full.", "A full disk stops deploys, builds and databases.",
			nextFixButton+"It lists what can be reclaimed and asks first. "+nextCLIFix, "disk.reclaim", KindAuto),
		ex("inodes", "The data volume is running out of file entries, not space.", "Writes fail even when free space remains.",
			"Press Fix on this check for the guided step that finds the folder with the most small files. A terminal command is shown there as a second option.", "inodes.free", KindGuided),
		ex("docker_root_disk", "The disk holding container storage is low on space.", "Image pulls and builds fail when it fills up.",
			"Open Doctor, then Disk, and review the cleanup suggestions before you apply one.", "", KindGuided),
		ex("disk_hygiene", "Images, build cache or volumes are taking a lot of space.", "Left alone they slowly fill the disk.",
			"Open Doctor, then Disk, and review the suggested cleanup. Nothing is deleted until you confirm.", "", KindGuided),
		ex("outside_cleanup", "Something outside the control plane removed images apps depend on, or a scheduled command can.", "A rollback fails when its image is gone.",
			"Open the app's deploy history and rerun a deploy whose image is gone, change the scheduled command on the server yourself, then press Re-check. Platform admins see the files with images integrity.", "", KindManual),
		ex("data_dir_writable", "The control plane cannot write to its data folder.", "Settings, secrets and backups cannot be saved.",
			"Fix the folder owner or permissions on the host, then press Re-check. The check details show the path.", "", KindManual),
		ex("ram", "The host has little free memory.", "Builds and apps get killed when memory runs out.",
			"Stop apps you do not need or add memory or swap, then press Re-check.", "", KindManual),
		ex("host_pressure", "The host is short of CPU or memory right now.", "New builds wait or run one at a time so the host stays reachable.",
			"Add swap, lower build concurrency or set memory limits on the biggest apps, then press Re-check.", "", KindManual),
		ex("service_name_namespace", "An app has a name with a slash or control character, or one reserved for control plane settings.", "Its secrets could share a namespace with parked or internal secrets, and its deploys are refused while it is named like one.",
			"Move the app to a plain lowercase name, delete the old one, then press Re-check.", "", KindManual),
		ex("name_namespace_collision", "An app, database or compose stack shares its name with another kind of resource.", "They share one secret namespace, so one can read or overwrite the other's credentials. The app is refused its database credentials while the clash exists.",
			"Copy what you need into a uniquely named resource, delete the duplicate, then press Re-check.", "", KindManual),
		ex("clock_skew", "The server clock is off.", "A drifting clock breaks certificates, sign in codes and signed requests.",
			nextFixButton+"It turns time sync on when it is off. Otherwise check the time service on the host, then press Re-check.", "host.timesync.enable", KindAuto),
		ex("host_swap", "The host has no swap.", "A memory spike makes the kernel kill processes, including the control plane.",
			nextFixButton+"It shows the size and undo steps, then creates the swapfile.", "host.swap.create", KindAuto),
		ex("low_memory_host", "This host has little memory and the low memory profile is not on.", "Idle apps and builds can crowd out the control plane.",
			"Set the profile to minimal and keep builds at one at a time, add swap if the host has none, then press Re-check.", "", KindManual),
		ex("old_platform", "A Coolify left over from a migration is still running on this server.", "It holds memory your apps could use.",
			"After every app has moved and is verified, follow the Retire Coolify step of the exit report, then press Re-check.", "", KindManual),
		ex("build_memory", "The host has less memory than a typical web build needs.", "Builds may fail with out-of-memory errors.",
			"Add swap or memory, or build on a bigger node. Open Settings, then Builds, to pick the build node.", "", KindGuided),
		ex("build_runners_leftover", "The elastic runner module is off but runner servers are still recorded.", "A leftover runner server keeps billing until it is removed.",
			"Leave them to be removed once idle, or destroy them from the nodes page, then press Re-check.", "", KindManual),
		ex("build_driver", "The build engine is set to Buildah but the buildah program is missing or too old.", "Builds on the control plane fail until it is installed.",
			"Install buildah 1.24 or newer, or set the build engine back to BuildKit in Settings and restart.", "", KindManual),
		ex("default_alert_rules", "Some default alert rules for disk usage, offline nodes, failed deploys or expiring certificates are missing.", "Those problems go unnoticed until something breaks.",
			nextFixButton+"It creates only the missing rules and adds no channel.", "alerts.defaults.create", KindAuto),
		ex("database_audit_health", "Some database explorer audit events were dropped or failed to write.", "The audit trail has gaps for that period.",
			"Raise the audit queue size in Settings, check the control plane disk, then press Re-check.", "", KindManual),
		ex("database_alerts", "One or more databases are crash looping, running out of connections, filling their disk or missing a backup.", "The affected database may stop accepting work or lose its recovery point.",
			"Open the named database's monitoring page, or its backup settings for a missing backup, then press Re-check.", "", KindManual),
		ex("personal_builder_owner", "A personal builder has no owner label.", "Under the default scope it receives no builds, so they run elsewhere.",
			"Add the builder.owner node label with a user id, or set build.personal_builder_scope to all in Settings.", "", KindManual),
		ex("build_placement", "The build placement refuses builds or names a node that no longer exists.", "With the control plane set to never build and no build node online, deploys fail at the build step.",
			"Bring a build node online, set build.control_plane_policy to last_resort, or fix the order with "+cli+" builds placement set.", "", KindManual),
		ex("build_queue", "The build queue has been paused or draining for a long time.", "New builds and webhook deploys wait in the queue until someone resumes it.",
			nextFixButton+"It shows who paused the queue and why before it resumes. Deployments, then Resume, does the same, and so does "+cli+" builds resume.", "builds.queue.resume", KindAuto),
		ex("build_cache_budget", "The builder cache is over its size budget.", "The disk fills with old build layers until another build prunes them.",
			"Let the next build prune the cache, raise build.cache_budget_max_mb in Settings, then Runtime settings, or set build.cache_budget to off.", "", KindManual),
		ex("unit_protection", "The control plane is not shielded from the kernel out-of-memory killer, or it was restarted after an unclean stop.", "On a crowded host the kernel can kill the control plane, and apps are unmanaged until it restarts.",
			"Open the check details, then on the host apply the protect command as root and restart the service. Add swap or lower build concurrency. See Host protection in the docs.", "", KindManual),
		ex("cpu", "The host processor is busy most of the time.", "Everything on the host slows down.",
			"Open Resources to see which app uses the most, then lower its limit or move it to another node.", "", KindGuided),
		ex("hardware_health", "The kernel reports a hardware fault, or an early sign of one, on this host.", "A failing disk, array or memory stick can lose data and take every app down.",
			"Back up now, open the check details to see which part is affected, then ask your provider to check the hardware.", "", KindManual),
		ex("disk_io_latency", "Writes to disk are slow.", "Every deploy and database on this host slows down, and freeing space does not help.",
			"Press Fix on this check for the guided step. A terminal command is shown there as a second option.", "disk.io.latency", KindGuided),
		ex("kernel_modules", "A kernel module that an installed app needs is not loaded on this host.", "The app can fail to start or lose a feature until the module is loaded.",
			"Open the check details to see which module is missing, load it on the host as root, then press Re-check.", "", KindManual),
		ex("database", "The control plane database did not answer in time.", "Without it the dashboard and API cannot work.",
			"Check the disk and memory checks first, then press Re-check. If it keeps failing, restore from the latest backup.", "", KindManual),
		ex("idle_footprint", "The control plane uses more memory or processor than an idle install should.", "It leaves less room for your apps.",
			"Open Resources and look for a busy background job, then press Re-check.", "", KindGuided),

		// Network
		ex("port_http", "Port 80 is not available to the proxy.", "Certificates cannot be issued and plain http links fail.",
			"Open the check details to see which process holds the port, stop it, then press Re-check.", "", KindManual),
		ex("port_https", "Port 443 is not available to the proxy.", "Secure links to your apps will not load.",
			"Open the check details to see which process holds the port, stop it, then press Re-check.", "", KindManual),
		ex("firewall", "The host firewall blocks the web ports.", "People outside cannot reach your apps or get certificates.",
			nextFixButton+"It opens only ports 80 and 443. "+nextCLIFix, "host.firewall.open_web_ports", KindAuto),
		ex("network", "A network setting on this host is not as expected.", "Apps may not reach each other or the internet.",
			"Open the check details for the exact item, follow the guided step, then press Re-check.", "", KindGuided),
		ex("dns_resolver", "This server cannot look up public host names.", "Image pulls, builds, certificates and webhooks fail one by one.",
			"Fix the name servers in /etc/resolv.conf or systemd-resolved, restart Docker, then press Re-check.", "", KindGuided),
		ex("dns_domains", "One or more of your domains does not point at this server.", "Visitors reach the wrong place or get an error.",
			"Open the app, go to Domains and press Check DNS for the record to add at your DNS provider.", "", KindGuided),
		ex("dashboard_https", "The dashboard is served over plain http.", "Passwords and sessions cross the network unencrypted.",
			"Open Settings, then Domain, and add a domain for the dashboard, then press Re-check.", "", KindGuided),
		ex("dashboard_url_https", "The saved dashboard address does not use https.", "Links in emails and logins point at an insecure address.",
			nextFixButton+"It switches the saved address to https once a certificate works.", "settings.dashboard_url.https", KindAuto),
		ex("ingress_peer", "The dashboard listens on a non-loopback address and the proxy reaches it from an address the app does not trust.", "Sign-in still works through the built-in proxy marker, but logs and IP based rules see a rewritten address.",
			"Bind the dashboard to 127.0.0.1 with APP_HTTP_ADDR, or add the shown address to APP_INGRESS_TRUSTED_PROXIES, then restart and press Re-check.", "", KindGuided),
		ex("cloudflare_tunnel_origin", "A firewall on this host blocks the Cloudflare tunnel connector from reaching it.", "Visitors on your public URL time out even though the tunnel is connected.",
			"Copy the shown command and run it on this host, or add the same rule to your firewall, then wait a minute and press Re-check.", "", KindGuided),
		ex("ingress_reach", "Levelrail runs in a container on a bridge network, so it cannot reach the apps it routes to.", "Deploys look healthy but visitors get a gateway error.",
			"Recreate the Levelrail container with host networking (network_mode: host, no ports), set APP_HTTP_ADDR on purpose, then press Re-check.", "", KindGuided),
		ex("registry", "An image registry cannot be reached from this host.", "Builds and deploys that pull from it fail.",
			"Check the registry address under Settings, then Registries, and the host's outbound network. Press Re-check afterwards.", "", KindGuided),
		ex("registry_mirror", "GitHub, ghcr.io or Docker Hub cannot be reached from this host.", "Installs, upgrades, builds and node setup that download from them fail or stall.",
			"If your network restricts them, set a registry mirror under Settings and follow the install from mainland China page. Press Re-check afterwards.", "", KindGuided),
		ex("dockerhub", "The Docker Hub token is rejected, or few pulls are left in the current window.", "Image pulls from Docker Hub fail or are refused until the limit resets.",
			"Open Integrations, then Docker Hub, and replace the token or check the remaining pulls. Press Re-check afterwards.", "", KindGuided),
		ex("cross_node_ingress", "Traffic cannot get from the entry node to an app on another node.", "Visitors see a TLS or gateway error.",
			"Open Nodes, pick the node and press Test connection. The mesh checks explain what is blocked.", "", KindGuided),
		ex("ingress_edge", "The edge proxy is not routing as configured.", "Some domains may not serve the right app.",
			"Open Domains and press Re-sync on the affected domain, then press Re-check.", "", KindGuided),
		ex("ingress_survives", "The proxy may not come back by itself after a restart.", "A reboot could take your apps offline until someone notices.",
			"Open the check details for the missing restart setting and apply it, then press Re-check.", "", KindGuided),
		ex("exposure", "An app or database port is open to the internet.", "Anyone can try to connect to it.",
			"Open the app, go to Exposure and switch it to proxied or private unless the open port is on purpose.", "", KindGuided),
		ex("mesh_dns", "The mesh DNS server is not reachable from your app containers.", "Lookups through it fail or are slow, and per-app DNS visibility stays empty.",
			"Free port 53 on the bridge address or open udp and tcp 53 from the Levelrail bridges in your host firewall, then press Re-check.", "", KindGuided),
		ex("cloud", "The cloud account that backs this host reports a problem.", "Firewall rules or addresses may differ from what you expect.",
			"Open Settings, then Cloud, and reconnect the account or review the listed finding.", "", KindGuided),
		ex("certificates", "A certificate is expired or about to expire.", "Browsers show a warning and visitors leave.",
			nextFixButton+"It asks for a new certificate now.", "certs.renew", KindAuto),
		ex("addons", "An add-on check found a problem: the signed index, a trusted root, an installed pack or its version requirement.", "Add-ons are verified data packs, so a failed signature, a changed pack or a revoked release must not be served.",
			"Open Settings, then Add-ons, and press Refresh. From a terminal, "+cli+" addons refresh re-verifies the index and removes revoked add-ons.", "", KindGuided),
		ex("cert_store", "Saving a certificate failed, or the disk that holds certificates is nearly full.", "Certificates may stop renewing, and browsers then show a warning.",
			"Free disk space on the data volume, then renew the certificate from Certificates and press Re-check.", "", KindManual),
		ex("certificate_budget", "You are close to the certificate issuer's rate limit.", "New domains may wait days for a certificate.",
			"Open Domains, then Certificates, to see the meter and remove domains you no longer use.", "", KindGuided),
		ex("reachability", "Some ports are not reachable from outside.", "Visitors cannot open your apps.",
			"Open Doctor, then Reachability, and follow the advice shown for each port.", "", KindGuided),
		ex("proxy_missing", "No proxy is installed to route web traffic.", "Your apps have no public address or certificate.",
			nextFixButton+"It installs the proxy. "+nextCLIFix, "proxy.install.traefik", KindAuto),
		ex("trusted_proxies", "The trusted proxy list does not match your setup.", "Client addresses in logs and rate limits may be wrong.",
			nextFixButton+"It saves the detected proxy addresses.", "settings.ingress.trusted_proxies", KindAuto),
		ex("webhook_public_url", "Webhooks have no public address to call back.", "Git pushes cannot trigger deploys.",
			nextFixButton+"It saves the dashboard address as the webhook address.", "settings.webhook_url.public", KindAuto),

		// Security
		ex("master_key_rotation", "The key that protects stored secrets is old.", "A leaked old key would expose every secret.",
			"Open Settings, then Security, and press Rotate master key.", "", KindGuided),
		ex("master_key_age", "The key that protects stored secrets has not been rotated for a long time.", "A leaked old key would expose every secret.",
			"Press Fix on this check for the guided step to rotate it.", "settings.master_key.age", KindGuided),
		ex("secret_binding", "A secret is not bound to the app that should use it.", "It may reach the wrong app or none.",
			"Open the app, go to Environment and bind the secret, then press Re-check.", "", KindGuided),
		ex("stale_secrets", "Some secret values have not changed in a long time.", "Old secrets widen the damage of a leak.",
			"Press Fix on this check for the guided step. Open each app's Environment tab and update the old values.", "secrets.stale.rotate", KindGuided),
		ex("notification_channel_secrets", "A notification channel is missing a secret it needs.", "Alerts for it will not be delivered.",
			"Open Settings, then Notifications, and re-enter the channel's secret.", "", KindGuided),
		ex("notification_channel_security_flags", "Some notification channels receive sign-in notices.", "Those notices carry other users' emails, browsers and IP addresses.",
			"Open Settings, then Notifications, and turn off the sign-in notice option on any channel whose destination you do not trust.", "", KindGuided),
		ex("notify_reachable", "No notification channel or email provider is configured.", "You only learn about outages by looking at the dashboard.",
			"Open Settings, then Notifications, and add a channel, or add an email provider under Settings, then Email.", "", KindGuided),
		ex("approval_without_session", "Shows how a sign-in with no other live session of the account is handled, and which ways exist to approve one.", "With hold and no way to approve, a sign-in waits until someone runs the host command.",
			"Open Security, then Policy. Send a test email or create a signin:approve token before choosing hold. On the server, security reset-approval-policy sets it back to allow.", "", KindGuided),
		ex("git_oauth_refresh", "Automatic token renewal for git connections is off, or a connection needs to be authorized again.", "A git connection stops working when its access token expires, and pushes or previews stop until someone reconnects.",
			"Open Settings, then Integrations, and press Reconnect on the connection, or turn git.oauth_refresh_enabled back on in Settings, then Runtime settings.", "", KindGuided),
		ex("secret_reveal_policy", "Showing secret values does not require a fresh confirmation.", "A stolen session could read secrets.",
			"Open Settings, then Security, and set secret reveal to require step-up.", "", KindGuided),
		ex("legacy_tokens", "Some API tokens use the old format.", "They cannot be limited or tracked like current tokens.",
			nextFixButton+"It converts them without changing their values. "+nextCLIFix, "tokens.legacy.migrate", KindAuto),
		ex("vault_legacy_paths", "Some apps read a legacy Vault path that no one has approved.", "Those apps are refused at start, because the platform credential would read a path outside the allowed prefixes.",
			"Open Settings, then Runtime settings, and add the path's prefix to the legacy Vault prefixes, or move the variable to a secret connection.", "", KindGuided),
		ex("git_connections", "A Git connection lost its access.", "The next deploy from that repository will fail.",
			"Open Settings, then Git connections, and press Reconnect.", "", KindGuided),
		ex("token_hygiene", "Some API tokens never expire or are unused.", "A leaked token keeps working.",
			"Open Settings, then Tokens, and revoke or shorten the listed tokens.", "", KindGuided),
		ex("tokens_hygiene", "There are too many live emergency tokens, expired tokens kept past the retention window, or tokens about to expire.", "A long token list hides the ones that matter, and an expired token that was still in use stops working without warning.",
			"Use the commands shown in the check: list the tokens, revoke the extra emergency ones, and prune the old expired ones. Each command previews before it changes anything.", "", KindGuided),
		ex("signature_pin", "Release signatures have not been pinned on this host.", "Upgrades accept releases with a checksum only.",
			"Open Settings, then Updates, and press Pin release signature.", "", KindGuided),
		ex("second_admin", "There is only one administrator.", "If that account is lost, nobody can sign in to manage the install.",
			"Press Fix on this check for the guided step to invite a second admin.", "settings.admin.second", KindGuided),
		ex("passkey_rp", "Passkeys are tied to an address you may change.", "Existing passkeys stop working if the address changes.",
			"Press Fix on this check for the guided step to set the passkey domain.", "settings.passkeys.rp_id", KindGuided),
		ex("email_sender", "No sender address is set for email.", "Invites and password resets cannot be sent.",
			"Press Fix on this check for the guided step to set the sender.", "settings.email.sender", KindGuided),

		// Backups
		ex("control_plane_backup", "The control plane has no recent backup.", "Losing the host would lose your settings and secrets.",
			nextFixButton+"It takes a backup now. "+nextCLIFix, "backup.control_plane.snapshot", KindAuto),
		ex("control_plane_dr", "The disaster recovery copy of the control plane is missing or old.", "A rebuilt host could not be restored.",
			nextFixButton+"It switches the schedule on when a destination and a recipient are saved. Otherwise open Settings, then Backups, and set an off-host destination.", "control_plane.dr.enable", KindAuto),
		ex("backup_freshness", "A database or volume backup is late.", "Recent data would be lost in a failure.",
			nextFixButton+"It backs up every late database and volume, one at a time. "+nextCLIFix, "backups.overdue.run", KindAuto),
		ex("backup_drill", "The latest restore test of a backup failed.", "A backup that cannot be restored is not a backup.",
			"Press Fix on this check for the guided step. Open Backups to see which restore test failed.", "backup.drill.failing", KindGuided),
		ex("update_available", "A newer Levelrail release is available.", "You miss fixes and improvements until you update.",
			"Open Settings, then Updates, or run the update command shown in the check.", "", KindManual),
		ex("agent_version_skew", "Some node agents run an older version than the control plane.", "Older agents may lack fixes and can behave differently from the rest of the fleet.",
			"Open Nodes and review the version skew card, then update the listed agents or let automatic updates handle it.", "", KindManual),
		ex("schedule_never_runs", "A saved schedule has no date it can ever run on, so it never fires.", "Backups, deploys or tasks on that schedule silently never happen. Nothing was turned off for you.",
			"Open the app, database or task named in the check details and edit or delete the schedule.", "", KindManual),
		ex("backups_configured", "Backups are turned off.", "Nothing protects your data from loss.",
			"Press Fix on this check for the guided step to turn on backups.", "settings.backups.enabled", KindGuided),

		// Nodes and mesh
		ex("nodes", "A remote node is offline or runs an older agent.", "Apps on it may be unreachable or behave differently.",
			"Open Nodes, pick the node and press Reconnect, or Update agent if it is behind.", "", KindGuided),
		ex("node_disk_budget", "A remote node holds unused container images over its disk budget.", "The node's disk can fill up and stop deploys and builds there.",
			"Open Settings, Cleanup, Disk and Docker and press Free space on that server under Remote nodes, or raise janitor.node_images_budget_gb (per server: janitor.node_images_budget_overrides).", "", KindGuided),
		ex("mesh", "The private network between nodes is not ready.", "Nodes cannot talk to each other.",
			"Open Nodes, then Mesh, and follow the failing step shown there.", "", KindGuided),
		ex("wireguard", "The private network tool cannot run with the access it has.", "Nodes cannot join the mesh.",
			"Press Fix on this check for the guided step. It shows the host change as a second option.", "mesh.wireguard.privileges", KindGuided),
		ex("udp_port", "The mesh port is taken by another program.", "Nodes cannot open tunnels to this host.",
			"Press Fix on this check to see which program holds the port and the guided step to free it.", "mesh.udp_port.holder", KindGuided),
		ex("public_address", "Other nodes do not know this host's public address.", "They cannot connect back to it.",
			nextFixButton+"It offers the detected addresses to choose from.", "mesh.public_address.set", KindAuto),
		ex("plugin_egress", "Plugins run in proxy egress mode but no sidecar image is set.", "Plugins that need the network stay down.",
			"Set the sidecar image, or change the plugins.egress_mode setting to open in Settings.", "", KindGuided),
		ex("docker_registry_trust", "Your own root CAs are trusted by builds, git and health checks, but not by the Docker daemon.", "Pulls from a registry signed by your own CA fail until each node trusts it.",
			"Copy the CA from GET /api/v1/tls/trust/bundle.pem to /etc/docker/certs.d/<registry host:port>/ca.crt on every node.", "", KindGuided),
		ex("scanner_image", "The vulnerability scanner image is referenced by a tag only.", "A moved tag could change the tool that judges your images.",
			"Set APP_SCANNER_IMAGE to the image with an @sha256: digest, or unset it to use the pinned default.", "", KindGuided),
		ex("telemetry_budget", "Stored metrics, logs and traces are near or over their disk budget.", "A small server can fill its disk with telemetry.",
			"Open Settings, preview the telemetry budget, then raise it, shorten retention or turn enforcement on.", "", KindGuided),
		ex("container_log_rotation", "Some containers keep a log with no size limit.", "A chatty app can fill the disk over time.",
			nextFixButton+"It sets the limits and restarts the affected apps one at a time.", "docker.logs.limit", KindAuto),
		ex("docker_logrotate_conflict", "A host logrotate rule truncates Docker's container logs.", "It fights Docker's own rotation and can leave log readers stuck, keeping dockerd busy.",
			"Delete the logrotate rule for /var/lib/docker/containers, then set the container log size and file count in Settings.", "", KindGuided),
		ex("docker_log_readers", "Docker log commands have been running for a long time.", "Each one keeps the Docker daemon working and can slow every app.",
			"List them with ps, stop the ones nobody is watching, then press Re-check.", "", KindGuided),
		ex("dockerd_cpu", "The Docker daemon has used a lot of CPU for a while.", "Deploys and apps slow down.",
			"Fix any log rotation conflict or stuck log readers reported here, then press Re-check.", "", KindGuided),
		ex("local_node", "This host is not registered as a node.", "The mesh cannot place apps on it.",
			"Open Nodes and press Add this host, then press Re-check.", "", KindGuided),
		ex("database_connections_high", "A database is close to its connection limit.", "New connections fail and apps show errors.",
			nextFixButton+"It turns on connection pooling for the database.", "database.connections.enable_pooler", KindAuto),

		// Hardware
		ex("gpus", "A graphics card is not usable by containers.", "GPU apps will not start.",
			"Open Nodes, pick the node and follow the GPU guided step to install the container toolkit.", "", KindGuided),
		ex("gpu_placement", "An app that needs a GPU is placed on a node without one.", "The app cannot start.",
			"Open the app, go to Placement and pick a node with a GPU.", "", KindGuided),
		ex("nas_client_tools", "The tools to mount network storage are missing on a node.", "Volumes on that storage cannot attach.",
			"Open Nodes, pick the node and follow the guided step to install the storage client, then press Re-check.", "", KindGuided),
	}
	m := make(map[string]Explanation, len(list))
	for _, e := range list {
		m[e.ID] = e
	}
	return m
}
