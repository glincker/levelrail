package api

type encryptionState string

const (
	encryptionOn      encryptionState = "encrypted"
	encryptionOff     encryptionState = "not_encrypted"
	encryptionUnknown encryptionState = "unknown"
)

type encryptionText struct{ reason, howTo, link string }

const (
	encHowDashboard = "Give the dashboard a domain served over HTTPS by the ingress or by your own TLS proxy, and open it only through that address."
	encHowCert      = "Add the domain and turn on public certificates (ACME) or upload a certificate, then check the served certificate with a client."
	encHowMesh      = "Turn on the node mesh on the Network page (a restart is needed) and allow its UDP port between hosts."
	encHowDBTLS     = "Turn on TLS in the database settings. Where optional mode is offered, move to required once clients support it."
	encHowBackupTLS = "Use an https, SFTP or https WebDAV endpoint for this target, then run a backup or a target check."
	encHowDumps     = "Turn on encrypted dumps for this target. It applies to new database dumps only."
	encHowKeyWrap   = "Wrap the master key with an external key service (see the security docs)."
)

// encryptionCatalog holds the wording for every row code; the dashboard translates by the same codes.
var encryptionCatalog = map[string]encryptionText{
	"source_unavailable":       {"The data for this section could not be read.", "", ""},
	"access_tls":               {"This request reached the control plane over TLS.", "", ""},
	"access_tls_local_proxy":   {"A TLS proxy on the same host received this request over HTTPS.", "", ""},
	"access_tls_remote_proxy":  {"A trusted proxy reports HTTPS from the client, but the hop from that proxy to the control plane is not observed.", encHowDashboard, "/domains"},
	"access_plain":             {"This request reached the control plane over plain HTTP.", encHowDashboard, "/domains"},
	"ingress_proxy_verified":   {"A recent check reached this domain through your proxy and saw a certificate that has not expired. The proxy to ingress hop is not covered.", "", ""},
	"ingress_proxy_unverified": {"TLS is terminated by a proxy and no recent successful check of it is recorded.", encHowCert, "/domains"},
	"ingress_cert_acme":        {"A certificate from a certificate authority is stored. This view does not probe what is served.", encHowCert, "/domains"},
	"ingress_cert_internal":    {"A self signed certificate from the internal issuer is stored. Clients cannot verify it, and this view does not probe what is served.", encHowCert, "/domains"},
	"ingress_cert_uploaded":    {"An uploaded certificate is on file. This view does not probe what is served.", "", ""},
	"ingress_cert_expired":     {"The stored certificate has expired.", encHowCert, "/domains"},
	"ingress_no_cert":          {"No certificate is stored for this domain.", encHowCert, "/domains"},
	"agent_mtls":               {"The agent is online over the mutual TLS agent channel.", "", ""},
	"agent_offline":            {"The node is not online, so its channel cannot be observed.", "Check the agent on that node.", "/nodes"},
	"agent_cert_problem":       {"The node is online but its recorded certificate is expired or revoked.", "Renew or re-enroll the agent.", "/nodes"},
	"mesh_off":                 {"The node mesh is off, so traffic between nodes is not encrypted by the platform.", encHowMesh, "/network"},
	"mesh_handshake":           {"A recent WireGuard handshake with this peer. Only traffic sent to mesh addresses is covered.", "", ""},
	"mesh_no_handshake":        {"The mesh is on but there is no recent handshake with this peer.", encHowMesh, "/network"},
	"same_host_isolated":       {"Apps on one host talk over Docker bridge networks. These isolate apps from each other but do not encrypt traffic.", "", ""},
	"db_no_tls_engine":         {"This engine has no TLS option here.", "", ""},
	"db_tls_off":               {"TLS is not enabled on this database.", encHowDBTLS, "/databases"},
	"db_tls_optional":          {"TLS is offered but plaintext connections are still accepted.", encHowDBTLS, "/databases"},
	"db_tls_configured":        {"TLS is configured with a self signed certificate. Live connections are not probed, and clients encrypt without verifying the server.", "", ""},
	"db_external_plain":        {"The connection to this external database is set to use no TLS.", "Change the TLS mode of the external database.", "/databases"},
	"db_external_configured":   {"A TLS mode is set for this external database. Live connections are not probed by this view.", "", ""},
	"backup_tls_proven":        {"The endpoint uses TLS or SSH and a backup or target check has succeeded against it.", "", ""},
	"backup_tls_configured":    {"The endpoint uses TLS or SSH, but no successful backup or target check is recorded.", encHowBackupTLS, "/backups"},
	"backup_plain":             {"The endpoint uses plain HTTP.", encHowBackupTLS, "/backups"},
	"backup_local":             {"A directory on the host: there is no network transport.", "", ""},
	"backup_share":             {"An NFS or SMB share: Levelrail cannot see whether the mount encrypts network traffic.", "", ""},
	"backup_scheme_unknown":    {"The transport cannot be told from the endpoint.", encHowBackupTLS, "/backups"},
	"backup_sealed":            {"The newest successful database dump found on this target is encrypted. Volume archives and older dumps are not covered.", "", ""},
	"backup_seal_unproven":     {"Encrypted dumps are on, but no recent encrypted dump is recorded on this target.", "Run a database backup to this target.", "/backups"},
	"backup_unsealed":          {"Backup contents are not encrypted by the platform. Storage side encryption is not visible here.", encHowDumps, "/backups"},
	"secrets_sealed":           {"Stored secret values are encrypted before they are written to the database.", "", ""},
	"secrets_unconfigured":     {"The secrets store is not configured on this control plane.", "", ""},
	"key_wrapped":              {"The master key at rest is wrapped by an external key service.", "", ""},
	"key_plain":                {"The master key file on the control plane host is not wrapped, so anyone who can read it and the database can decrypt.", encHowKeyWrap, ""},
	"key_unknown":              {"The way the master key is stored cannot be checked (for example when it comes from the environment).", encHowKeyWrap, ""},
}

// ref: c1a460f26d6b
