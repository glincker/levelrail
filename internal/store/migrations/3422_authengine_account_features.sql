-- 0017: audit accountability fields and tamper-evident hash chain.
-- Rows written before this migration keep chain_seq NULL and are reported as
-- unchained by the verifier; they are never rewritten.
ALTER TABLE theauth_audit_events ADD COLUMN subject_id TEXT NOT NULL DEFAULT '';
ALTER TABLE theauth_audit_events ADD COLUMN actor_id TEXT NOT NULL DEFAULT '';
ALTER TABLE theauth_audit_events ADD COLUMN policy_version TEXT NOT NULL DEFAULT '';
ALTER TABLE theauth_audit_events ADD COLUMN approver_id TEXT NOT NULL DEFAULT '';
ALTER TABLE theauth_audit_events ADD COLUMN delegation_chain TEXT NOT NULL DEFAULT '[]';
ALTER TABLE theauth_audit_events ADD COLUMN input_provenance TEXT NOT NULL DEFAULT '{}';
-- Keyed pseudonyms of the personal ids. The hash covers these instead of the raw
-- ids, so erasing a user (nulling actor_user_id etc.) leaves the chain intact.
ALTER TABLE theauth_audit_events ADD COLUMN actor_user_pseudonym TEXT NOT NULL DEFAULT '';
ALTER TABLE theauth_audit_events ADD COLUMN subject_pseudonym TEXT NOT NULL DEFAULT '';
ALTER TABLE theauth_audit_events ADD COLUMN actor_pseudonym TEXT NOT NULL DEFAULT '';
ALTER TABLE theauth_audit_events ADD COLUMN approver_pseudonym TEXT NOT NULL DEFAULT '';
ALTER TABLE theauth_audit_events ADD COLUMN chain_key TEXT NOT NULL DEFAULT '';
ALTER TABLE theauth_audit_events ADD COLUMN chain_seq INTEGER;
ALTER TABLE theauth_audit_events ADD COLUMN prev_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE theauth_audit_events ADD COLUMN hash TEXT NOT NULL DEFAULT '';

-- One chain per chain_key (the organization id, or '' for global events).
-- NULL chain_seq rows (legacy) never collide.
CREATE UNIQUE INDEX IF NOT EXISTS theauth_audit_chain_idx ON theauth_audit_events (chain_key, chain_seq);

-- Per-installation secret for the pseudonyms above. Created lazily by the first
-- chained write; there is only ever one row.
CREATE TABLE IF NOT EXISTS theauth_audit_secrets (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    secret     BLOB NOT NULL,
    created_at INTEGER NOT NULL
);

ALTER TABLE theauth_api_tokens ADD COLUMN agent_id TEXT;
CREATE INDEX idx_theauth_api_tokens_agent ON theauth_api_tokens (agent_id) WHERE agent_id IS NOT NULL;

-- 0019: single use approval requests for guarded agent tool calls
-- (policy/toolguard). A request is pending until approved_at is set and spent
-- once consumed_at is set. Times are Unix microseconds, 0 meaning unset for
-- expires_at. No foreign keys: agent ids may belong to external registries.
CREATE TABLE IF NOT EXISTS theauth_tool_approvals (
    id          TEXT PRIMARY KEY,
    agent_id    TEXT NOT NULL,
    action      TEXT NOT NULL,
    resource    TEXT NOT NULL,
    requirement TEXT NOT NULL DEFAULT '',
    tier        TEXT NOT NULL DEFAULT '',
    reason      TEXT NOT NULL DEFAULT '',
    approver    TEXT NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL,
    expires_at  INTEGER NOT NULL DEFAULT 0,
    approved_at INTEGER,
    consumed_at INTEGER
);

CREATE INDEX IF NOT EXISTS theauth_tool_approvals_expires_idx ON theauth_tool_approvals (expires_at);

-- 0020: OAuth 2.1 authorization server clients (RFC 7591), including the
-- per-client access token policy (format, signing alg, RFC 9396 detail types)
-- and the OIDC client metadata document. List columns hold JSON arrays, times
-- are Unix microseconds, booleans are 0 or 1. owner_kind disambiguates the four
-- legal owners; exactly one owner id is set unless the client is anonymous.
-- Owner ids carry no foreign keys: the 0029 triggers remove a client when its
-- owning user or organization is deleted, and agents live in their own table.
CREATE TABLE IF NOT EXISTS theauth_oauth_clients (
    id                               TEXT PRIMARY KEY,
    client_id                        TEXT NOT NULL,
    client_secret_hash               BLOB,
    client_name                      TEXT NOT NULL DEFAULT '',
    redirect_uris                    TEXT NOT NULL DEFAULT '[]',
    grant_types                      TEXT NOT NULL DEFAULT '[]',
    response_types                   TEXT NOT NULL DEFAULT '[]',
    scope                            TEXT NOT NULL DEFAULT '',
    token_endpoint_auth_method       TEXT NOT NULL DEFAULT 'client_secret_basic',
    application_type                 TEXT NOT NULL DEFAULT 'web',
    contacts                         TEXT NOT NULL DEFAULT '[]',
    logo_uri                         TEXT NOT NULL DEFAULT '',
    policy_uri                       TEXT NOT NULL DEFAULT '',
    tos_uri                          TEXT NOT NULL DEFAULT '',
    jwks_uri                         TEXT NOT NULL DEFAULT '',
    jwks                             BLOB,
    software_id                      TEXT NOT NULL DEFAULT '',
    software_version                 TEXT NOT NULL DEFAULT '',
    owner_kind                       TEXT NOT NULL CHECK (owner_kind IN ('user', 'organization', 'agent', 'anonymous')),
    owner_user_id                    TEXT,
    owner_organization_id            TEXT,
    owner_agent_id                   TEXT,
    anonymous_registered             INTEGER NOT NULL DEFAULT 0,
    registration_access_hash         BLOB,
    created_at                       INTEGER NOT NULL,
    updated_at                       INTEGER NOT NULL,
    access_token_format              TEXT NOT NULL DEFAULT '',
    access_token_signed_response_alg TEXT NOT NULL DEFAULT '',
    authorization_details_types      TEXT NOT NULL DEFAULT '[]',
    oidc_metadata                    TEXT NOT NULL DEFAULT '{}',
    CHECK (
        (owner_kind = 'user'         AND owner_user_id         IS NOT NULL AND owner_organization_id IS NULL AND owner_agent_id IS NULL) OR
        (owner_kind = 'organization' AND owner_organization_id IS NOT NULL AND owner_user_id         IS NULL AND owner_agent_id IS NULL) OR
        (owner_kind = 'agent'        AND owner_agent_id        IS NOT NULL AND owner_user_id         IS NULL AND owner_organization_id IS NULL) OR
        (owner_kind = 'anonymous'    AND owner_user_id IS NULL AND owner_organization_id IS NULL AND owner_agent_id IS NULL)
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS theauth_oauth_clients_client_id_uq ON theauth_oauth_clients (client_id);
CREATE INDEX IF NOT EXISTS theauth_oauth_clients_owner_user_idx ON theauth_oauth_clients (owner_user_id);
CREATE INDEX IF NOT EXISTS theauth_oauth_clients_owner_org_idx ON theauth_oauth_clients (owner_organization_id);
CREATE INDEX IF NOT EXISTS theauth_oauth_clients_owner_agent_idx ON theauth_oauth_clients (owner_agent_id);

-- 0021: single use OAuth authorization codes. The code column holds whatever
-- key the server derives (a SHA-256 hash), never a plaintext credential. The
-- consume step is a DELETE ... RETURNING, so exactly one caller wins. Carries
-- the RFC 9396 authorization_details document and the authentication context
-- (auth_time as Unix microseconds with NULL meaning none, acr, and amr as a
-- space separated list). No foreign keys: the 0029 triggers remove codes when
-- their client, user or organization is deleted.
CREATE TABLE IF NOT EXISTS theauth_oauth_authorization_codes (
    code                  TEXT PRIMARY KEY,
    client_id             TEXT NOT NULL,
    user_id               TEXT NOT NULL,
    organization_id       TEXT,
    redirect_uri          TEXT NOT NULL,
    scope                 TEXT NOT NULL DEFAULT '[]',
    resource              TEXT NOT NULL,
    code_challenge        TEXT NOT NULL,
    code_challenge_method TEXT NOT NULL DEFAULT 'S256',
    nonce                 TEXT NOT NULL DEFAULT '',
    expires_at            INTEGER NOT NULL,
    created_at            INTEGER NOT NULL,
    authorization_details BLOB,
    auth_time             INTEGER,
    acr                   TEXT NOT NULL DEFAULT '',
    amr                   TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS theauth_oauth_authorization_codes_expires_idx ON theauth_oauth_authorization_codes (expires_at);
CREATE INDEX IF NOT EXISTS theauth_oauth_authorization_codes_client_idx ON theauth_oauth_authorization_codes (client_id);
CREATE INDEX IF NOT EXISTS theauth_oauth_authorization_codes_user_idx ON theauth_oauth_authorization_codes (user_id);

-- 0022: rotating OAuth refresh tokens. family_id links a rotation chain so a
-- replayed token can revoke the whole family. auth_code_hash ties a family to
-- the authorization code it was first issued from (code replay revokes it),
-- dpop_jkt holds the sender constraint, and the remaining columns carry RFC
-- 9396 authorization_details and the authentication context unchanged through
-- the chain.
CREATE TABLE IF NOT EXISTS theauth_oauth_refresh_tokens (
    id                    TEXT PRIMARY KEY,
    hash                  BLOB NOT NULL,
    family_id             TEXT NOT NULL,
    client_id             TEXT NOT NULL,
    user_id               TEXT,
    agent_id              TEXT,
    scope                 TEXT NOT NULL DEFAULT '[]',
    resource              TEXT NOT NULL,
    parent_jti            TEXT NOT NULL DEFAULT '',
    issued_at             INTEGER NOT NULL,
    expires_at            INTEGER NOT NULL,
    revoked_at            INTEGER,
    revocation_note       TEXT NOT NULL DEFAULT '',
    dpop_jkt              TEXT NOT NULL DEFAULT '',
    auth_code_hash        TEXT NOT NULL DEFAULT '',
    authorization_details BLOB,
    auth_time             INTEGER,
    acr                   TEXT NOT NULL DEFAULT '',
    amr                   TEXT NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX IF NOT EXISTS theauth_oauth_refresh_tokens_hash_uq ON theauth_oauth_refresh_tokens (hash);
CREATE INDEX IF NOT EXISTS theauth_oauth_refresh_tokens_family_idx ON theauth_oauth_refresh_tokens (family_id);
CREATE INDEX IF NOT EXISTS theauth_oauth_refresh_tokens_user_idx ON theauth_oauth_refresh_tokens (user_id);
CREATE INDEX IF NOT EXISTS theauth_oauth_refresh_tokens_agent_idx ON theauth_oauth_refresh_tokens (agent_id);
CREATE INDEX IF NOT EXISTS theauth_oauth_refresh_tokens_client_idx ON theauth_oauth_refresh_tokens (client_id);
CREATE INDEX IF NOT EXISTS theauth_oauth_refresh_tokens_auth_code_idx ON theauth_oauth_refresh_tokens (auth_code_hash) WHERE auth_code_hash <> '';

-- 0023: access token denylist backing opt-in access token revocation. An entry
-- is keyed by the token jti and lapses at the token's own expiry, so the table
-- only ever holds live revocations; writers prune lapsed rows opportunistically.
CREATE TABLE IF NOT EXISTS theauth_oauth_revoked_jtis (
    jti        TEXT PRIMARY KEY,
    expires_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS theauth_oauth_revoked_jtis_expires_idx ON theauth_oauth_revoked_jtis (expires_at);

-- 0024: JWKS signing keys for the authorization server. State machine:
-- next -> current -> previous -> retired. Private bytes are stored encrypted
-- by the caller. The partial unique index allows at most one current key per
-- algorithm, so a racing rotation cannot leave two current keys for one alg.
CREATE TABLE IF NOT EXISTS theauth_jwks_keys (
    kid         TEXT PRIMARY KEY,
    alg         TEXT NOT NULL,
    use_        TEXT NOT NULL DEFAULT 'sig',
    public_jwk  BLOB NOT NULL,
    private_enc BLOB NOT NULL,
    state       TEXT NOT NULL CHECK (state IN ('next', 'current', 'previous', 'retired')),
    created_at  INTEGER NOT NULL,
    promoted_at INTEGER,
    retired_at  INTEGER
);

CREATE INDEX IF NOT EXISTS theauth_jwks_keys_state_idx ON theauth_jwks_keys (state);
CREATE UNIQUE INDEX IF NOT EXISTS theauth_jwks_one_current_per_alg ON theauth_jwks_keys (alg) WHERE state = 'current';

-- 0025: RFC 9126 pushed authorization requests. One row per request_uri. The
-- consume step is a conditional UPDATE on consumed_at IS NULL and expiry, so a
-- request is redeemed at most once.
CREATE TABLE IF NOT EXISTS theauth_pushed_authorization_requests (
    request_uri TEXT PRIMARY KEY,
    payload     BLOB NOT NULL,
    expires_at  INTEGER NOT NULL,
    consumed_at INTEGER
);

CREATE INDEX IF NOT EXISTS theauth_pushed_authorization_requests_expires_idx ON theauth_pushed_authorization_requests (expires_at);

-- 0026: opaque (reference) access tokens. Only the SHA-256 hash of a token is
-- stored. claims holds the JSON claim set a JWT would have carried so
-- introspection answers the same way for both formats.
CREATE TABLE IF NOT EXISTS theauth_oauth_opaque_access_tokens (
    hash       BLOB PRIMARY KEY,
    jti        TEXT NOT NULL,
    client_id  TEXT NOT NULL,
    claims     BLOB NOT NULL,
    issued_at  INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    revoked_at INTEGER
);

CREATE INDEX IF NOT EXISTS theauth_oauth_opaque_access_tokens_expires_idx ON theauth_oauth_opaque_access_tokens (expires_at);

-- 0027: OAuth device authorization grant (RFC 8628). Codes are stored only as
-- keyed hashes. There are deliberately no foreign keys on client_id (CIMD
-- clients have no client row) or on user ids (rows are short lived and the
-- contract allows unknown ids). scope is a JSON array; times are Unix
-- microseconds.
CREATE TABLE IF NOT EXISTS theauth_device_authorizations (
    id               TEXT PRIMARY KEY,
    device_code_hash BLOB NOT NULL,
    user_code_hash   BLOB NOT NULL,
    client_id        TEXT NOT NULL,
    scope            TEXT NOT NULL DEFAULT '[]',
    resource         TEXT NOT NULL DEFAULT '',
    status           TEXT NOT NULL,
    user_id          TEXT,
    interval_seconds INTEGER NOT NULL DEFAULT 5,
    last_poll_at     INTEGER,
    created_at       INTEGER NOT NULL,
    expires_at       INTEGER NOT NULL,
    decided_at       INTEGER
);

CREATE UNIQUE INDEX IF NOT EXISTS theauth_device_authorizations_device_hash_uq ON theauth_device_authorizations (device_code_hash);
CREATE UNIQUE INDEX IF NOT EXISTS theauth_device_authorizations_user_hash_uq ON theauth_device_authorizations (user_code_hash);
CREATE INDEX IF NOT EXISTS theauth_device_authorizations_expires_idx ON theauth_device_authorizations (expires_at);

-- 0028: initial access tokens for dynamic client registration. Only the token
-- hash is stored. Redemption is a conditional UPDATE bounded by max_uses.
-- No foreign keys: organization and creator ids are advisory.
CREATE TABLE IF NOT EXISTS theauth_registration_tokens (
    id              TEXT PRIMARY KEY,
    token_hash      BLOB NOT NULL,
    token_prefix    TEXT NOT NULL DEFAULT '',
    label           TEXT NOT NULL DEFAULT '',
    organization_id TEXT,
    scopes          TEXT NOT NULL DEFAULT '[]',
    grant_types     TEXT NOT NULL DEFAULT '[]',
    max_uses        INTEGER NOT NULL DEFAULT 1,
    uses            INTEGER NOT NULL DEFAULT 0,
    created_by      TEXT,
    created_at      INTEGER NOT NULL,
    expires_at      INTEGER NOT NULL,
    last_used_at    INTEGER,
    revoked_at      INTEGER
);

CREATE UNIQUE INDEX IF NOT EXISTS theauth_registration_tokens_hash_uq ON theauth_registration_tokens (token_hash);
CREATE INDEX IF NOT EXISTS theauth_registration_tokens_org_idx ON theauth_registration_tokens (organization_id, created_at DESC);

-- 0029: cascade cleanup for the authorization server tables. The OAuth tables
-- carry no foreign keys (codes and tokens may reference ids the contract does
-- not require to exist), so these triggers reproduce the ON DELETE CASCADE the
-- other backends get from their schema: deleting a client removes its codes,
-- refresh tokens and opaque tokens; deleting a user or an organization removes
-- the clients it owns and the codes and refresh tokens issued to it.
CREATE TRIGGER IF NOT EXISTS theauth_oauth_clients_cascade AFTER DELETE ON theauth_oauth_clients
BEGIN
    DELETE FROM theauth_oauth_authorization_codes WHERE client_id = OLD.client_id;
    DELETE FROM theauth_oauth_refresh_tokens WHERE client_id = OLD.client_id;
    DELETE FROM theauth_oauth_opaque_access_tokens WHERE client_id = OLD.client_id;
END;

CREATE TRIGGER IF NOT EXISTS theauth_oauth_users_cascade AFTER DELETE ON theauth_users
BEGIN
    DELETE FROM theauth_oauth_clients WHERE owner_user_id = OLD.id;
    DELETE FROM theauth_oauth_authorization_codes WHERE user_id = OLD.id;
    DELETE FROM theauth_oauth_refresh_tokens WHERE user_id = OLD.id;
END;

CREATE TRIGGER IF NOT EXISTS theauth_oauth_organizations_cascade AFTER DELETE ON theauth_organizations
BEGIN
    DELETE FROM theauth_oauth_clients WHERE owner_organization_id = OLD.id;
    DELETE FROM theauth_oauth_authorization_codes WHERE organization_id = OLD.id;
END;

-- 0030: agent identities and their credentials (port of postgres 0012).
-- Exactly one of owner_user_id / organization_id is set. client_id is unique
-- and mirrors an OAuth client id, but no foreign key is declared so the table
-- does not depend on the OAuth server tables. Ids are ULID text, times are
-- Unix microseconds, scope_grant is a JSON array. No foreign keys to users or
-- organizations: agent ids may belong to external registries and the shared
-- contract suites insert owners that have no row.
CREATE TABLE IF NOT EXISTS theauth_agents (
    id              TEXT PRIMARY KEY,
    owner_user_id   TEXT,
    organization_id TEXT,
    name            TEXT NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','suspended','revoked')),
    client_id       TEXT NOT NULL UNIQUE,
    scope_grant     TEXT NOT NULL DEFAULT '[]',
    created_at      INTEGER NOT NULL,
    last_active_at  INTEGER,
    CHECK (
        (owner_user_id IS NOT NULL AND organization_id IS NULL) OR
        (owner_user_id IS NULL     AND organization_id IS NOT NULL)
    )
);
CREATE INDEX IF NOT EXISTS idx_theauth_agents_owner_user ON theauth_agents (owner_user_id) WHERE owner_user_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_theauth_agents_organization ON theauth_agents (organization_id) WHERE organization_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_theauth_agents_status ON theauth_agents (status);

CREATE TABLE IF NOT EXISTS theauth_agent_credentials (
    id           TEXT PRIMARY KEY,
    agent_id     TEXT NOT NULL,
    kind         TEXT NOT NULL CHECK (kind IN ('secret','x509','jwk')),
    value_enc    BLOB NOT NULL,
    created_at   INTEGER NOT NULL,
    expires_at   INTEGER,
    last_used_at INTEGER,
    revoked_at   INTEGER
);
CREATE INDEX IF NOT EXISTS idx_theauth_agent_credentials_agent ON theauth_agent_credentials (agent_id, created_at);

-- 0031: delegation grants (port of postgres 0013). One live grant per
-- (user, agent, resource); a revoked grant frees the tuple so a fresh grant
-- can replace it (matches the memory adapter and the shared contract suite).
-- Times are Unix microseconds, scope_grant is a JSON array. No foreign keys.
CREATE TABLE IF NOT EXISTS theauth_delegation_grants (
    id                   TEXT PRIMARY KEY,
    user_id              TEXT NOT NULL,
    agent_id             TEXT NOT NULL,
    organization_id      TEXT,
    scope_grant          TEXT NOT NULL DEFAULT '[]',
    resource             TEXT NOT NULL,
    max_duration_seconds INTEGER NOT NULL,
    created_at           INTEGER NOT NULL,
    expires_at           INTEGER,
    revoked_at           INTEGER,
    revocation_note      TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_theauth_delegation_grants_live
    ON theauth_delegation_grants (user_id, agent_id, resource) WHERE revoked_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_theauth_delegation_grants_user ON theauth_delegation_grants (user_id, created_at);
CREATE INDEX IF NOT EXISTS idx_theauth_delegation_grants_agent ON theauth_delegation_grants (agent_id, created_at);

-- 0032: durable JTI replay cache for RFC 7523 client assertions and bearer
-- grant assertions (theauth.JWTBearerStorage). expires_at is Unix microseconds.
CREATE TABLE IF NOT EXISTS theauth_jwt_bearer_jtis (
    jti        TEXT PRIMARY KEY,
    expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_theauth_jwt_bearer_jtis_expires ON theauth_jwt_bearer_jtis (expires_at);

-- 0033: CIBA (RFC 9509) backchannel authentication requests, one row per
-- POST /oauth/bc-authorize call. status is one of pending, approved, denied,
-- consumed, expired. scope is a JSON array stored as TEXT. Times are Unix
-- microseconds; last_poll_at is NULL until the first poll. client_id has no
-- foreign key because the OAuth client table is owned by another migration
-- range and may be backed by an external registry.
CREATE TABLE IF NOT EXISTS theauth_backchannel_requests (
    auth_req_id               TEXT PRIMARY KEY,
    client_id                 TEXT NOT NULL,
    user_id                   TEXT REFERENCES theauth_users (id) ON DELETE SET NULL,
    login_hint                TEXT NOT NULL DEFAULT '',
    login_hint_token          TEXT NOT NULL DEFAULT '',
    id_token_hint             TEXT NOT NULL DEFAULT '',
    scope                     TEXT NOT NULL DEFAULT '[]',
    binding_message           TEXT NOT NULL DEFAULT '',
    client_notification_token TEXT NOT NULL DEFAULT '',
    status                    TEXT NOT NULL DEFAULT 'pending',
    access_token              TEXT NOT NULL DEFAULT '',
    refresh_token             TEXT NOT NULL DEFAULT '',
    id_token                  TEXT NOT NULL DEFAULT '',
    poll_interval             INTEGER NOT NULL DEFAULT 5,
    last_poll_at              INTEGER,
    expires_at                INTEGER NOT NULL,
    created_at                INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS theauth_backchannel_requests_client_idx ON theauth_backchannel_requests (client_id);
CREATE INDEX IF NOT EXISTS theauth_backchannel_requests_status_idx ON theauth_backchannel_requests (status);
CREATE INDEX IF NOT EXISTS theauth_backchannel_requests_expires_idx ON theauth_backchannel_requests (expires_at);

-- 0034: record how a session authenticated. auth_methods is a JSON array of
-- the RFC 8176 amr values proved so far (in order) and auth_time the last
-- proof in unix microseconds. Both are NULL on sessions created before this
-- migration, which readers treat as "no record".
ALTER TABLE theauth_sessions ADD COLUMN auth_methods TEXT;
ALTER TABLE theauth_sessions ADD COLUMN auth_time INTEGER;

-- 0035: optional agent expiry in unix microseconds. NULL means the agent never expires. Past
-- the timestamp the agent is treated as inactive (agent_expired). No backfill needed.
ALTER TABLE theauth_agents ADD COLUMN expires_at INTEGER;

-- 0036: audit write order. recorded_at_us is a per-chain strictly increasing
-- microsecond stamp assigned by the writer inside the chained append, and
-- event is the shared event name (NULL when the action has none). Neither
-- column is part of the chain hash, so chains written before this migration
-- keep verifying. Mirrors postgres 0032 and mysql 0031.
-- SQLite cannot add a column with an expression default, so both columns are
-- plain nullable columns and a trigger stamps rows written by an older binary.
ALTER TABLE theauth_audit_events ADD COLUMN recorded_at_us INTEGER;
ALTER TABLE theauth_audit_events ADD COLUMN event TEXT;

-- created_at is stored in microseconds, so the backfill is a straight copy.
UPDATE theauth_audit_events SET recorded_at_us = created_at WHERE recorded_at_us IS NULL;

-- Backfill the event from the documented action mapping. Actions that do not
-- map stay NULL.
UPDATE theauth_audit_events SET event = CASE action
    WHEN 'agent.authorize' THEN 'authorize'
    WHEN 'agent.authorize_denied' THEN 'authorize'
    WHEN 'agent.token_minted' THEN 'authorize.token'
    WHEN 'agent.token_denied' THEN 'authorize.token'
    WHEN 'policy.decision' THEN 'policy.evaluate'
    WHEN 'delegation.granted' THEN 'delegation.create'
    WHEN 'delegation.revoked' THEN 'delegation.revoke'
    WHEN 'agent.created' THEN 'agent.create'
    WHEN 'agent.revoked' THEN 'agent.revoke'
    WHEN 'agent.cascade.revoked' THEN 'agent.cascade.revoked'
    WHEN 'approval.request' THEN 'approval.request'
    WHEN 'tool_approval.approved' THEN 'approval.approve'
    WHEN 'tool_approval.denied' THEN 'approval.deny'
    WHEN 'vault.token.issued' THEN 'vault.read'
    WHEN 'audit.events_dropped' THEN 'audit.write_failed'
END
WHERE event IS NULL;

-- Rows inserted by a binary that predates this migration carry no stamp, so
-- keyset paging would skip them. Default the stamp to created_at.
CREATE TRIGGER IF NOT EXISTS theauth_audit_recorded_default AFTER INSERT ON theauth_audit_events
WHEN NEW.recorded_at_us IS NULL
BEGIN
    UPDATE theauth_audit_events SET recorded_at_us = NEW.created_at WHERE id = NEW.id;
END;

-- Keyset paging indexes, global, per organization and per event.
CREATE INDEX IF NOT EXISTS theauth_audit_recorded_idx ON theauth_audit_events (recorded_at_us, id);
CREATE INDEX IF NOT EXISTS theauth_audit_org_recorded_idx ON theauth_audit_events (organization_id, recorded_at_us, id);
CREATE INDEX IF NOT EXISTS theauth_audit_event_recorded_idx ON theauth_audit_events (event, recorded_at_us, id);

-- 0037: approval decisions for guarded agent tool calls. opened_by feeds the four-eyes check,
-- denied_by and denied_at record a human denial, expired_at records the first time an overdue
-- request was noticed (so the expiry is audited once), and arguments_hash binds a request to the
-- arguments the approver saw (hex SHA-256, empty for rows opened before this migration). Mirrors
-- postgres 0034 and mysql 0032. Times are Unix microseconds.
ALTER TABLE theauth_tool_approvals ADD COLUMN opened_by TEXT NOT NULL DEFAULT '';
ALTER TABLE theauth_tool_approvals ADD COLUMN denied_by TEXT NOT NULL DEFAULT '';
ALTER TABLE theauth_tool_approvals ADD COLUMN denied_at INTEGER;
ALTER TABLE theauth_tool_approvals ADD COLUMN expired_at INTEGER;
ALTER TABLE theauth_tool_approvals ADD COLUMN arguments_hash TEXT NOT NULL DEFAULT '';

-- 0038: per period secrets for rotating audit pseudonyms. One row per period (whole days
-- since the epoch divided by the rotation length). Deleting a row shreds the period: the
-- pseudonyms written under it can no longer be recomputed or linked. The chain hash covers
-- the stored pseudonyms, not these secrets, so shredding keeps the chain verifying.
-- Separate from theauth_audit_secrets, which holds the single installation secret.
CREATE TABLE IF NOT EXISTS theauth_audit_period_secrets (
    period     INTEGER PRIMARY KEY,
    secret     BLOB NOT NULL,
    created_at INTEGER NOT NULL
);

-- 0039: device registry parity. Join tokens gain a use counter so one token can enroll many
-- devices (bulk enrollment), and theauth_iot_devices gets an index for key thumbprint lookups.
-- Existing redeemed tokens count as one use of one.
ALTER TABLE theauth_device_join_tokens ADD COLUMN max_uses INTEGER NOT NULL DEFAULT 1;
ALTER TABLE theauth_device_join_tokens ADD COLUMN uses INTEGER NOT NULL DEFAULT 0;
UPDATE theauth_device_join_tokens SET uses = 1 WHERE redeemed_at IS NOT NULL AND uses = 0;
CREATE INDEX IF NOT EXISTS theauth_iot_devices_thumbprint_idx ON theauth_iot_devices (key_thumbprint, created_at DESC);

-- 0040: quorum (two person) approvals for guarded agent tool calls. required_approvals is how many
-- distinct approvers a request needs (1 is the ordinary single approver flow, so every existing row
-- keeps its behavior). theauth_tool_approval_votes holds one row per approver who approved; the
-- primary key on (approval_id, approver) is what counts each approver once under concurrent
-- decisions. Mirrors postgres 0037 and mysql 0037. Times are Unix microseconds.
ALTER TABLE theauth_tool_approvals ADD COLUMN required_approvals INTEGER NOT NULL DEFAULT 1;

CREATE TABLE IF NOT EXISTS theauth_tool_approval_votes (
    approval_id TEXT NOT NULL,
    approver    TEXT NOT NULL,
    voted_at    INTEGER NOT NULL,
    PRIMARY KEY (approval_id, approver)
);

-- 0041: two indexes on theauth_tool_approvals, each added after EXPLAIN showed the plan.
--
-- theauth_tool_approvals_pending_idx is a partial index over undecided approvals only. The overdue
-- sweep (ListOverdueToolApprovals) filters on those four NULL columns, but the old plan walked the
-- whole expires_at index, so its cost grew with every approval ever opened. The index holds only
-- the rows the sweep wants, so the cost follows the pending count. The WHERE clause repeats the
-- sweep's own terms, which is what lets SQLite prove the index applies.
--
-- theauth_tool_approvals_created_idx serves the admin list (ORDER BY created_at DESC, id ASC with
-- a LIMIT), which scanned and sorted the table.
--
-- Mirrors postgres 0038. MySQL has no partial indexes and is left alone. Times are Unix microseconds.
CREATE INDEX IF NOT EXISTS theauth_tool_approvals_pending_idx ON theauth_tool_approvals (expires_at, id)
    WHERE approved_at IS NULL AND consumed_at IS NULL AND denied_at IS NULL AND expired_at IS NULL AND expires_at > 0;
CREATE INDEX IF NOT EXISTS theauth_tool_approvals_created_idx ON theauth_tool_approvals (created_at DESC, id ASC);

-- 0042: attestation state on the device record. attestation_claims holds the JSON claims a verifier
-- proved at enrollment (securityLevel, verifiedBootState, appId and so on), or the empty string for a
-- device enrolled without hardware evidence. app_attest_counter is the highest Apple App Attest
-- assertion counter accepted for the device key, advanced by one conditional UPDATE.
ALTER TABLE theauth_iot_devices ADD COLUMN attestation_claims TEXT NOT NULL DEFAULT '';
ALTER TABLE theauth_iot_devices ADD COLUMN app_attest_counter INTEGER NOT NULL DEFAULT 0;

-- 0037: remembered device sign-ins (persistent sessions). Times are unix microseconds.
-- Downgrade: only read when Config.PersistentSessions is set, so older code leaves these
-- tables unused and harmless. Dropping them signs every remembered device out.
CREATE TABLE IF NOT EXISTS theauth_session_families (
    id                   TEXT PRIMARY KEY,
    user_id              TEXT NOT NULL REFERENCES theauth_users (id) ON DELETE CASCADE,
    session_id           TEXT NOT NULL,
    previous_session_id  TEXT,
    generation           BIGINT NOT NULL,
    parent_generation    BIGINT NOT NULL,
    rerotated_from       BIGINT NOT NULL,
    verifier_hash        BLOB NOT NULL,
    method               TEXT NOT NULL DEFAULT '',
    auth_methods         TEXT,
    auth_time            INTEGER NOT NULL,
    user_agent           TEXT NOT NULL DEFAULT '',
    ip                   TEXT NOT NULL DEFAULT '',
    label                TEXT NOT NULL DEFAULT '',
    created_at           INTEGER NOT NULL,
    rotated_at           INTEGER NOT NULL,
    last_used_at         INTEGER NOT NULL,
    used_at              INTEGER,
    idle_timeout_seconds BIGINT NOT NULL,
    expires_at           INTEGER NOT NULL,
    forgotten_at         INTEGER,
    revoked_at           INTEGER,
    revoke_reason        TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS theauth_session_families_user_id_idx ON theauth_session_families (user_id);
CREATE INDEX IF NOT EXISTS theauth_session_families_session_id_idx ON theauth_session_families (session_id);
CREATE INDEX IF NOT EXISTS theauth_session_families_previous_session_idx ON theauth_session_families (previous_session_id);
CREATE INDEX IF NOT EXISTS theauth_session_families_expires_idx ON theauth_session_families (expires_at);

CREATE TABLE IF NOT EXISTS theauth_session_family_tokens (
    family_id     TEXT NOT NULL REFERENCES theauth_session_families (id) ON DELETE CASCADE,
    verifier_hash BLOB NOT NULL,
    generation    BIGINT NOT NULL,
    created_at    INTEGER NOT NULL,
    PRIMARY KEY (family_id, verifier_hash)
);

-- 0044: connected apps. One revocation watermark per (user, client), plus the indexes revoking by
-- user and client uses. No foreign keys: a watermark must outlive a deleted user or client, and
-- CIMD clients have no row. Times are unix microseconds.
-- Downgrade: only read when Config.ConnectedApps is set, so older code leaves it unused.
CREATE TABLE IF NOT EXISTS theauth_oauth_grant_revocations (
    user_id    TEXT NOT NULL,
    client_id  TEXT NOT NULL,
    revoked_at INTEGER NOT NULL,
    completed_at INTEGER NOT NULL DEFAULT 0,
    expires_at INTEGER NOT NULL,
    PRIMARY KEY (user_id, client_id)
);

CREATE INDEX IF NOT EXISTS theauth_oauth_grant_revocations_expires_idx ON theauth_oauth_grant_revocations (expires_at);
CREATE INDEX IF NOT EXISTS theauth_oauth_refresh_tokens_user_client_idx ON theauth_oauth_refresh_tokens (user_id, client_id);
CREATE INDEX IF NOT EXISTS theauth_oauth_authorization_codes_user_client_idx ON theauth_oauth_authorization_codes (user_id, client_id);
CREATE INDEX IF NOT EXISTS theauth_oauth_opaque_access_tokens_jti_idx ON theauth_oauth_opaque_access_tokens (jti);

-- 0045: sign-in notices. Known devices per user and "this was not me" links, hashes only.
-- Times are unix microseconds.
-- Downgrade: only read when Config.SigninNotices is set, so older code leaves these tables unused.
CREATE TABLE IF NOT EXISTS theauth_known_devices (
    user_id      TEXT NOT NULL REFERENCES theauth_users (id) ON DELETE CASCADE,
    device_hash  BLOB NOT NULL,
    created_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    PRIMARY KEY (user_id, device_hash)
);

CREATE INDEX IF NOT EXISTS theauth_known_devices_seen_idx ON theauth_known_devices (last_seen_at);

CREATE TABLE IF NOT EXISTS theauth_signin_reports (
    token_hash  BLOB PRIMARY KEY,
    id          TEXT NOT NULL,
    user_id     TEXT NOT NULL REFERENCES theauth_users (id) ON DELETE CASCADE,
    device_hash BLOB,
    user_agent  TEXT NOT NULL DEFAULT '',
    ip_prefix   TEXT NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL,
    expires_at  INTEGER NOT NULL,
    used_at     INTEGER
);

CREATE INDEX IF NOT EXISTS theauth_signin_reports_user_idx ON theauth_signin_reports (user_id);
CREATE INDEX IF NOT EXISTS theauth_signin_reports_expires_idx ON theauth_signin_reports (expires_at);

-- 0046: self serve email change. Pending confirm links and undo links, token hashes only.
-- Times are unix microseconds.
-- Downgrade: only read when Config.EmailChange is set, so older code leaves this table unused.
CREATE TABLE IF NOT EXISTS theauth_email_changes (
    token_hash BLOB PRIMARY KEY,
    id         TEXT NOT NULL,
    user_id    TEXT NOT NULL REFERENCES theauth_users (id) ON DELETE CASCADE,
    kind       TEXT NOT NULL,
    old_email  TEXT NOT NULL COLLATE NOCASE,
    new_email  TEXT NOT NULL COLLATE NOCASE,
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    used_at    INTEGER,
    old_email_verified_at INTEGER,
    session_id TEXT NOT NULL,
    requested_at INTEGER
);

CREATE UNIQUE INDEX IF NOT EXISTS theauth_email_changes_pending_uq ON theauth_email_changes (user_id) WHERE kind = 'confirm';
CREATE INDEX IF NOT EXISTS theauth_email_changes_user_idx ON theauth_email_changes (user_id);
CREATE INDEX IF NOT EXISTS theauth_email_changes_old_idx ON theauth_email_changes (old_email);
CREATE INDEX IF NOT EXISTS theauth_email_changes_expires_idx ON theauth_email_changes (expires_at);

-- 0047: SSO domain claims on SAML connections (needs 0014). One verified holder per domain. The
-- token is published in DNS, so it is stored as is. Times are unix microseconds.
-- Downgrade: only read when Config.SSODomains is set, so older code leaves this table unused.
CREATE TABLE IF NOT EXISTS theauth_sso_domains (
    id              TEXT PRIMARY KEY,
    connection_id   TEXT NOT NULL REFERENCES theauth_saml_connections (id) ON DELETE CASCADE,
    domain          TEXT NOT NULL,
    token           TEXT NOT NULL,
    created_at      INTEGER NOT NULL,
    verified_at     INTEGER,
    last_checked_at INTEGER,
    failed_checks   INTEGER NOT NULL DEFAULT 0
);

CREATE UNIQUE INDEX IF NOT EXISTS theauth_sso_domains_conn_uq ON theauth_sso_domains (connection_id, domain);
CREATE UNIQUE INDEX IF NOT EXISTS theauth_sso_domains_verified_uq ON theauth_sso_domains (domain) WHERE verified_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS theauth_sso_domains_domain_idx ON theauth_sso_domains (domain);
CREATE INDEX IF NOT EXISTS theauth_sso_domains_due_idx ON theauth_sso_domains (last_checked_at) WHERE verified_at IS NOT NULL;

