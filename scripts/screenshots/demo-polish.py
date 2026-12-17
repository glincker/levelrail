#!/usr/bin/env python3
"""Demo-only polish for screenshot captures (applied by capture-demo.sh to a scratch
demo data dir after `demo seed`). Makes the estate look settled and full: owner role,
a timed build log, fictional certificates with a served check, library certificates,
I/O counters, node host readings, calm read alerts, dismissed first-run cards.
Everything is fictional and never touches a real instance."""
import json, math, random, sqlite3, subprocess, sys, tempfile
from datetime import datetime, timedelta, timezone
from pathlib import Path

data = Path(sys.argv[1])
NOW = datetime.now(timezone.utc)
rnd = random.Random(7)


def iso(t):
    return t.strftime("%Y-%m-%dT%H:%M:%SZ")


db = sqlite3.connect(data / "levelrail.db")
tdb = sqlite3.connect(data / "telemetry.db")

# --- owner role, newest deploy with a BuildKit log that has timings -------------------
ATTEMPT = "dep_storefront-api_009"
LOG = [
    (0.0, "#1 [internal] load build definition from Dockerfile"), (0.1, "#1 transferring dockerfile: 486B done"),
    (0.2, "#1 DONE 0.1s"), (0.3, "#2 [internal] load metadata for docker.io/library/node:22-slim"), (0.9, "#2 DONE 0.6s"),
    (1.0, "#3 [internal] load build context"), (1.2, "#3 transferring context: 1.84MB 0.2s done"), (1.3, "#3 DONE 0.2s"),
    (1.4, "#4 [1/6] FROM docker.io/library/node:22-slim"), (1.4, "#4 CACHED"), (1.5, "#5 [2/6] WORKDIR /app"), (1.5, "#5 CACHED"),
    (1.6, "#6 [3/6] COPY package.json package-lock.json ./"), (1.6, "#6 CACHED"),
    (1.7, "#7 [4/6] RUN --mount=type=cache,target=/root/.npm npm ci --omit=dev"),
    (4.3, "#7 2.514 added 214 packages from the npm cache in 2s"), (4.6, "#7 DONE 2.9s"),
    (4.7, "#8 [5/6] COPY . ."), (5.1, "#8 DONE 0.4s"), (5.2, "#9 [6/6] RUN npm run build"),
    (6.0, "#9 0.812 > storefront-api@3.4.1 build"), (6.0, "#9 0.813 > tsc -p tsconfig.build.json"), (11.9, "#9 DONE 6.7s"),
    (12.0, "#10 exporting to image"), (12.5, "#10 exporting layers 0.5s done"), (12.7, "#10 writing image sha256:3e4169b0c2a9 done"),
    (12.8, "#10 naming to registry.internal/storefront-api:3e4169b done"), (12.9, "#10 DONE 0.8s"),
    (15.5, "starting 2 replicas, health check GET /healthz"), (19.0, "replica 1 healthy in 3.1s, replica 2 healthy in 3.4s"),
    (21.0, "traffic switched to storefront-api:3e4169b, previous release kept for rollback"), (21.5, "deploy complete, container healthy"),
]
db.execute("UPDATE users SET abilities='[\"root\"]', role_id=NULL WHERE id='user_demo_visitor'")
start = NOW.replace(microsecond=0) - timedelta(minutes=4)
db.execute("UPDATE deploy_attempts SET started_at=?, finished_at=? WHERE id=?", (iso(start), iso(start + timedelta(seconds=22)), ATTEMPT))
tdb.execute("DELETE FROM deploy_logs WHERE attempt_id=?", (ATTEMPT,))
base = int(start.timestamp() * 1e9)
for i, (sec, msg) in enumerate(LOG):
    tdb.execute("INSERT INTO deploy_logs (attempt_id, stream, ts, message) VALUES (?,?,?,?)", (ATTEMPT, "stdout", base + int(sec * 1e9) + i, msg))
# Every deploy is settled, none queued or running, with a believable duration.
db.execute("""UPDATE deploy_attempts SET status='succeeded', error='',
    finished_at=strftime('%Y-%m-%dT%H:%M:%SZ', datetime(started_at, '+' || (40 + abs(random() % 90)) || ' seconds'))
    WHERE status IN ('queued','running')""")

# --- certificates: served by the proxy, one uploaded, one internal --------------------
PLAN = {
    "shop.demo.levelrail.com": ("le", 74, 16), "www.demo.levelrail.com": ("le", 74, 16), "api.demo.levelrail.com": ("le", 61, 29),
    "admin.demo.levelrail.com": ("le", 52, 38), "automation.demo.levelrail.com": ("le", 45, 45), "billing.demo.levelrail.com": ("custom", 212, 153),
    "cms.demo.levelrail.com": ("le", 83, 7), "docs.demo.levelrail.com": ("le", 68, 22), "inference.demo.levelrail.com": ("le", 39, 51),
    "status-internal.demo.levelrail.com": ("internal", 28, 1), "www-marketing.demo.levelrail.com": ("le", 57, 33),
}
ISS = {"le": ("/C=US/O=Let's Encrypt/CN=R11", "acme-v02.api.letsencrypt.org-directory"),
       "internal": ("/CN=Caddy Local Authority - ECC Intermediate", "local"),
       "custom": ("/C=US/O=Acme Cloud Inc/CN=Acme Cloud Issuing CA 2", "custom")}


def sh(*a, cwd):
    subprocess.run(a, cwd=cwd, check=True, capture_output=True)


hosts = []
with tempfile.TemporaryDirectory() as tmp:
    for kind, (subj, _) in ISS.items():
        sh("openssl", "req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-nodes", "-keyout", f"{kind}.key", "-out", f"{kind}.crt", "-subj", subj, "-days", "900", cwd=tmp)
    for n, (domain, (kind, left, age)) in enumerate(PLAN.items()):
        subj, folder = ISS[kind]
        (Path(tmp) / "ext.cnf").write_text(f"subjectAltName=DNS:{domain}\nextendedKeyUsage=serverAuth\n")
        sh("openssl", "req", "-new", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-nodes", "-keyout", "leaf.key", "-out", "leaf.csr", "-subj", f"/CN={domain}", cwd=tmp)
        sh("openssl", "x509", "-req", "-in", "leaf.csr", "-CA", f"{kind}.crt", "-CAkey", f"{kind}.key", "-set_serial", str(1000 + n),
           "-not_before", (NOW - timedelta(days=age)).strftime("%Y%m%d%H%M%SZ"), "-not_after", (NOW + timedelta(days=left)).strftime("%Y%m%d%H%M%SZ"),
           "-extfile", "ext.cnf", "-out", "leaf.crt", cwd=tmp)
        pem = (Path(tmp) / "leaf.crt").read_bytes() + (Path(tmp) / f"{kind}.crt").read_bytes()
        db.execute("INSERT OR REPLACE INTO cert_storage (key, value, modified_at) VALUES (?,?,?)",
                   (f"certificates/{folder}/{domain}/{domain}.crt", pem, iso(NOW - timedelta(days=age))))
        if kind == "custom":
            db.execute("INSERT OR REPLACE INTO domain_tls_cert (domain, uploaded_at, expires_at) VALUES (?,?,?)",
                       (domain, iso(NOW - timedelta(days=age)), iso(NOW + timedelta(days=left))))
        hosts.append({"host": domain, "expected": "uploaded" if kind == "custom" else "automatic", "issuer": subj.split("CN=")[-1],
                      "not_after": iso(NOW + timedelta(days=left)), "sans": [domain], "status": "ok"})
db.execute("INSERT OR REPLACE INTO tls_served_result (id, result) VALUES (1, ?)",
           (json.dumps({"checked_at": iso(NOW - timedelta(minutes=12)), "interval_minutes": 360, "skipped": 0, "hosts": hosts}),))

# Company certificates in the library, plus one request waiting for the company CA.
f = iso
for i, (cid, name, sans, left, age, iss) in enumerate([
    ("acme-wildcard", "Acme wildcard 2027", ["*.acme.example.test", "acme.example.test"], 188, 177, "Acme Cloud Issuing CA 2"),
    ("payments-edge", "Payments edge", ["pay.demo.levelrail.com", "checkout.demo.levelrail.com"], 301, 64, "Acme Cloud Issuing CA 2"),
    ("internal-mesh", "Internal mesh", ["*.mesh.demo.levelrail.com"], 94, 271, "Acme Internal Root CA")]):
    db.execute("INSERT OR REPLACE INTO tls_library_cert (id,name,active_version,status,created_at,created_by) VALUES (?,?,?,?,?,?)", (cid, name, 1, "active", f(NOW - timedelta(days=age)), "user_demo_visitor"))
    db.execute("INSERT OR REPLACE INTO tls_library_version (cert_id,version,sans_json,issuer,not_before,not_after,fingerprint,secret_ref,created_at) VALUES (?,?,?,?,?,?,?,?,?)",
               (cid, 1, json.dumps(sans), iss, f(NOW - timedelta(days=age)), f(NOW + timedelta(days=left)), ("%02x" % (17 + i * 40)) * 32, f"tls-library/{cid}/1", f(NOW - timedelta(days=age))))
db.execute("INSERT OR REPLACE INTO tls_library_requests (id,name,sans,key_algorithm,csr_pem,secret_ref,status,created_by,created_at) VALUES (?,?,?,?,?,?,?,?,?)",
           ("req_demo_1", "Partner portal", json.dumps(["partners.demo.levelrail.com"]), "ecdsa-p256", "-----BEGIN CERTIFICATE REQUEST-----\nZGVtbw==\n-----END CERTIFICATE REQUEST-----\n",
            "tls-library/req_demo_1/key", "pending", "user_demo_visitor", f(NOW - timedelta(days=2))))

# --- telemetry: app network and disk I/O, node host readings ---------------------------
rows = []
svcs = [r[0] for r in tdb.execute("select distinct resource_id from metric_samples where metric='cpu_percent'")]
for i, sid in enumerate(svcs):
    ts = [r[0] for r in tdb.execute("select ts from metric_samples where resource_id=? and metric='cpu_percent' order by ts", (sid,))]
    rx = tx = rd = wr = 0.0
    prev = ts[0]
    unit = 20e3 * (1 + i % 5)
    for x in ts:
        dt = x - prev
        prev = x
        wave = 1 + 0.5 * math.sin(x / 5400 + i)
        rx += unit * 3 * wave * dt * rnd.uniform(.8, 1.2); tx += unit * 5 * wave * dt * rnd.uniform(.8, 1.2)
        rd += unit * .4 * dt * rnd.uniform(.5, 1.5); wr += unit * .9 * wave * dt * rnd.uniform(.6, 1.4)
        rows += [(sid, "network_rx_bytes", x, rx), (sid, "network_tx_bytes", x, tx), (sid, "disk_read_bytes", x, rd), (sid, "disk_write_bytes", x, wr)]
for i, nid in enumerate(r[0] for r in tdb.execute("select distinct resource_id from metric_samples where resource_id like 'node:%'").fetchall()):
    ts = [r[0] for r in tdb.execute("select ts from metric_samples where resource_id=? and metric='disk_used_bytes' order by ts", (nid,))]
    tot = [4, 8, 16, 8, 4, 2, 8, 16, 8, 4][i % 10] * (1 << 30)
    for x in ts:
        w = .5 + .5 * math.sin(x / 7200 + i)
        used = tot * (.38 + .06 * w + .02 * (i % 5))
        rows += [(nid, "host_cpu_busy_percent", x, 8 + 22 * w + rnd.uniform(-2, 2) + i * 1.5), (nid, "host_cpu_steal_percent", x, rnd.uniform(0, .6)),
                 (nid, "host_cpu_cores", x, 2 + i % 3 * 2), (nid, "memory_total_bytes", x, tot), (nid, "memory_available_bytes", x, tot - used)]
tdb.executemany("INSERT OR REPLACE INTO metric_samples (resource_id,metric,ts,value) VALUES (?,?,?,?)", rows)

# --- calm alerts, read inbox, builders, dismissed first-run cards, ingress -------------
adb = sqlite3.connect(data / "alerting.db")
adb.execute("UPDATE alert_history SET severity='info'")
adb.execute("INSERT OR REPLACE INTO inbox_read_state (principal, read_before) VALUES ('user:user_demo_visitor', '2099-01-01T00:00:00Z')")
adb.execute("INSERT OR REPLACE INTO inbox_prefs (principal,min_severity,updated_at) VALUES ('user:user_demo_visitor','info',?)", (iso(NOW),))
adb.commit()
db.execute("UPDATE nodes SET accepts_build_workloads=1 WHERE id IN ('node_build_nyc_1','node_edge_fra_1')")
db.execute("INSERT OR REPLACE INTO user_preference_docs (user_id,key,value,updated_at) VALUES ('user_demo_visitor','quickstart','{\"skipped\":[],\"dismissed\":true}',?)", (iso(NOW),))
db.execute("INSERT OR REPLACE INTO user_onboarding (user_id,state,current_step,flow_version,started_at,completed_at,dismissed_at,updated_at) VALUES ('user_demo_visitor','completed','done',99,?,?,?,?)", (iso(NOW),) * 4)
# No HTTPS-only fields: sign-in over the plain loopback address must keep working.
db.execute("""UPDATE ingress_settings SET primary_domain='demo.levelrail.com', acme_enabled=1, acme_email='ops@example.test',
    acme_directory_url='https://acme-v02.api.letsencrypt.org/directory', public_https_port=443,
    apps_base_domain='apps.demo.levelrail.com', dns_cname_target='edge.demo.levelrail.com', dns_ttl_seconds=300""")
# Delivery metrics: commit times for lead time, and three old failed deploys that were fixed by the next one.
db.execute("""UPDATE deploy_attempts SET held_request = json_object('commit_sha', commit_sha,
    'commit_at', strftime('%Y-%m-%dT%H:%M:%SZ', datetime(started_at, '-' || (15 + abs(random() % 40)) || ' minutes')))
    WHERE status='succeeded' AND commit_sha <> ''""")
db.execute("""UPDATE deploy_attempts SET status='failed', error='health check did not pass within 60s' WHERE id IN (
    SELECT d.id FROM deploy_attempts d WHERE d.status='succeeded' AND d.service_name NOT IN ('marketing-site','storefront-api','storefront-web')
    AND d.started_at < strftime('%Y-%m-%dT%H:%M:%SZ','now','-6 days')
    AND EXISTS (SELECT 1 FROM deploy_attempts n WHERE n.service_name=d.service_name AND n.status='succeeded' AND n.started_at > d.started_at)
    GROUP BY d.service_name ORDER BY d.started_at DESC LIMIT 3)""")
# Build history so the build stats cards load: one run per settled deploy.
db.execute("DELETE FROM build_runs")
for app, tag, started in db.execute("SELECT service_name, commit_sha, started_at FROM deploy_attempts WHERE status='succeeded'").fetchall():
    steps = 10
    cached = rnd.randint(3, 8)
    db.execute("INSERT INTO build_runs (app_name,tag,started_at,duration_ms,queue_wait_ms,status,cached_steps,total_steps,platform,image_bytes,peak_memory_mb) VALUES (?,?,?,?,?,?,?,?,?,?,?)",
               (app, (tag or "main")[:7], started, rnd.randint(22, 140) * 1000, rnd.randint(0, 3) * 1000, "success", cached, steps, "linux/amd64", rnd.randint(80, 420) << 20, rnd.randint(180, 900)))
# Settled estate: backups scheduled everywhere, the security-notices prompt answered, calm worker disk,
# and apps placed across the fleet so every node shows usage.
db.execute("UPDATE desired_databases SET backup_schedule='0 3 * * *', backup_target_id='bt_demo_archive', backup_retain=7 WHERE backup_schedule=''")
db.execute("INSERT OR REPLACE INTO service_volume_backups (service_name, volume_name, backup_target_id, backup_schedule, backup_retain) VALUES ('n8n','n8n-data','bt_demo_archive','0 4 * * *',7)")
db.execute("INSERT OR REPLACE INTO runtime_settings (key,value,actor,updated_at) VALUES ('updates.announcements','off','demo',?)", (iso(NOW),))
tdb.execute("""UPDATE metric_samples SET value = value * 0.5 / (SELECT 0.82)
    WHERE resource_id='node:node_worker_sgp_1' AND metric='disk_used_bytes'""")
placement = {"kiosk-ui-pi-site-a-1": "node_pi_site_a_1", "kiosk-ui-pi-site-a-2": "node_pi_site_a_2", "kiosk-ui-pi-site-b-1": "node_pi_site_b_1"}
fleet = [r[0] for r in db.execute("SELECT id FROM nodes WHERE accepts_app_workloads=1 AND id NOT LIKE 'node_pi_site%' ORDER BY id")]
for i, (name,) in enumerate(db.execute("SELECT name FROM desired_services WHERE kind='service' AND name NOT LIKE 'kiosk-ui-%' ORDER BY name").fetchall()):
    placement[name] = fleet[i % len(fleet)]
# Apps the hero shots open stay on the control plane: a remote placement reads as degraded in the fake runtime.
for keep in ("marketing-site", "storefront-web", "storefront-api", "checkout-worker", "n8n"):
    placement.pop(keep, None)
for name, node in placement.items():
    db.execute("UPDATE desired_services SET node_id=? WHERE name=?", (node, name))
db.execute("UPDATE environments SET protected=0 WHERE id='env_platform_production'")
db.commit(); tdb.commit()
print("demo polish applied")
