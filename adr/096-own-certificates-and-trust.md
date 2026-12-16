# ADR 096: Own certificates library and trusted root CAs

Status: Accepted (2026-12-16)

## Context

Operators with a corporate or private CA need to serve their own
certificates for many hosts at once, and need the platform to trust their
own roots. TLS mistakes are visible to every visitor, so the rules below are
fixed and each has a test.

## Decisions

**Library.** A library certificate is a named record with numbered versions.
Metadata (names, issuer, validity, fingerprint) is in SQLite. Chain and key
are in the secrets store, one service per version
(`tls-library/<id>/v<n>-<suffix>`). Keys are input only: no response, log or
audit entry carries PEM. Replace adds a version and serves it. Rollback
serves an earlier kept version. `tls.library.versions_kept` bounds history,
and a pruned or removed version has its key erased before its row.

**Precedence.** A per-app upload beats the library. Among library
certificates an exact name beats a wildcard, then the later expiry, then the
lowest id. A wildcard covers one label and never the apex. Names compare
without case, in punycode.

**SNI pinning.** Every host the library serves gets a TLS connection policy
that selects its certificate by tag, so cache order never decides. The
policy keeps the edge hardening fields, and a catch-all policy stays last.

**Automatic issuance.** Covered hosts are skipped and removed from issuance
policies while `tls.library.skip_acme_for_covered` is on, as is a wildcard
subject a library certificate names exactly.

**OCSP.** `tls.library.ocsp_stapling` is one global switch for all loaded
certificates, per-app uploads included, while the library holds one.

**Trust store.** Operator root CAs are merged with the system roots and
swapped live. They apply to git fetches, git provider API calls, deploy
preflight, health and certificate monitors, deploy hooks, builds (`SSL_CERT_FILE`, `GIT_SSL_CAINFO`) and, when
`tls.trust.push_to_agents` is on, agent outbound HTTPS. They never change the
agent to control plane mTLS link. The Docker daemon keeps its own trust.

**Agents and nodes.** Public ingress runs on the control plane. A replica on
another node is an upstream address, so there is no per-node certificate
distribution.

## Failure behaviour

- A read or secrets error keeps the last good certificate, so a transient
  fault never unloads it or starts a burst of certificate orders.
- Removal, disabling, expiry or a key never read since start leaves the
  hosts with ordinary issuance, never with no TLS.
- Trust removal fails closed: if the remaining anchors cannot be reapplied,
  every own root is dropped.
- A bad trust bundle keeps the previous pool, so system roots are never lost.
- A failed library write changes nothing and is audited with its status.

## Limits

Upload bodies are capped at 256 KB. A chain has at most
`tls.library.max_chain_certs` certificates. RSA keys need 2048 bits and ECDSA
keys 256 bits. CA certificates, certificates without DNS names and
certificates without server authentication are refused, and so are Ed25519
leaves. A trust entry holds one CA certificate. An incomplete or
untrusted chain is a warning, since private CAs are expected.

## Test matrix

Packages: I = `internal/ingress`, R = `internal/reconcile/ingress`,
A = `internal/api`, N = `kit/netguard`, G = `internal/agent`.

| Case | Expected | Test |
| --- | --- | --- |
| Bad, missing or encrypted key | refused | I `TestValidateLibraryCertRefusals` |
| Key does not match | refused | I `TestValidateLibraryCert`, A `TestTLSLibraryAPI` |
| Wrong chain order, repeated certificates | repaired | I `TestValidateLibraryCert`, `TestValidateLibraryCertRepairsChain` |
| Damaged or cut off intermediate | refused | I `TestValidateLibraryCertRefusals` |
| Expired, not yet valid | refused | I `TestValidateLibraryCert`, `TestValidateLibraryCertRefusals` |
| Names do not match a host | host stays automatic | I `TestTLSLibraryServesRemoteBackendAndLeavesApexAutomatic` |
| Wildcard vs apex, two labels deep | not covered | I `TestCoversWildcardOneLabelNotApex` |
| Punycode and case | punycode covered; coverage converts saved hosts | I `TestCoversIDNAndCase`, A `TestTLSLibraryCoverageUsesPunycodeHosts` |
| Two library certificates overlap | exact, later expiry, lowest id | I `TestSelectLibraryCertPrecedence`, `TestSelectLibraryCertTieIsDeterministic` |
| Per-app upload and library | upload wins | I `TestTLSLibraryConfigGolden`, A `TestTLSLibraryCoverageAppUploadBeatsLibraryAndVersionsArePruned` |
| Replace, rollback, expired rollback | API versions, expired is 409 | A `TestTLSLibraryAPI` |
| Active version row changes | reconciler serves that version | R `TestController_TLSLibrary_DeleteWhileInUseAndRollback` |
| API rollback and delete to served certificate | served certificate follows | handshake proof on vps3 |
| Key formats, CRLF, encrypted, Ed25519 | accepted or refused | I `TestValidateLibraryCertKeyAndFileFormats` |
| Private CA in the trust store | counts as trusted | A `TestTLSLibraryValidateTrustsATrustStoreCA` |
| Preview wildcard named by a certificate | not ordered | I `TestTLSLibraryStopsOrderingACoveredPreviewWildcard` |
| Transient store or secrets error | last good certificate served | R `TestController_TLSLibrary_TransientErrorKeepsTheLastGoodCertificate` |
| Restart | identical config | R `TestController_TLSLibrary_SameConfigAfterRestart`, A `TestTLSTrustRestartPushSettingAndFailClosedRemoval` |
| Expired, key never read, library off | automatic issuance | R `TestController_TLSLibrary_FallsBackToAutomaticIssuance` |
| Row removed from the store while in use | automatic issuance, earlier config | R `TestController_TLSLibrary_DeleteWhileInUseAndRollback` |
| Replica on another node | same certificate selection | I `TestTLSLibraryServesRemoteBackendAndLeavesApexAutomatic`; per-node config n/a |
| Empty library | byte identical config | I `TestEmptyTLSLibraryLeavesConfigByteIdentical` |
| CA as leaf, chain cap, weak key | refused | I `TestValidateLibraryCert`, `TestValidateLibraryCertRefusals` |
| Oversized upload | 400 | A `TestTLSLibraryFailurePathsAreAuditedAndChangeNothing`, `TestTrustAnchorProblemAndUploadCap` |
| Audit on failure paths | an entry with that action and status, no PEM | A `TestTLSLibraryFailurePathsAreAuditedAndChangeNothing`, `TestTLSLibraryWithoutMasterKeyStoresNothing` |
| Own CA for git and monitors | verified | N `TestTrustRootsOnGuardedClientAndRawHandshake` |
| Own CA for builds | env points at bundle | N `TestTrustRootsBundleFileAndBuildEnv` |
| Own CA for agents | pushed, bad bundle ignored | G `TestTrustBundleRejectsNonCAAndKeepsPrevious`, A `TestTLSTrustRestartPushSettingAndFailClosedRemoval` |
| Weak, expired or early CA | refused | A `TestTrustAnchorProblemAndUploadCap` |
| Removal cannot be reapplied | all own roots dropped | A `TestTLSTrustRestartPushSettingAndFailClosedRemoval` |
| Real handshake: exact, wildcard, pinned overlap, no certificate request for covered hosts, stapling | served chain is the chosen one | handshake proof on vps3 |
| Real handshake after delete or expiry | automatic certificate served | handshake proof on vps3 |
| Private CA git clone and build | succeeds | handshake proof on vps3 |
