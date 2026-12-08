package api

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/connprofile"
	"github.com/glincker/levelrail/internal/connprofile/signed"
	"github.com/glincker/levelrail/internal/edsig"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	profileStepUpApp = "connection-profiles"
	// Credential values that travel in a sealed bundle live under this service name, one per credential name.
	profileCredentialService = "connection-profile/"
	profileCredentialEnv     = "value"
	auditActionProfileExport = "connection_profile.export"
	profileHeldThis          = "this"
	profileHeldRemote        = "remote"
	auditActionProfileTrust  = "connection_profile.trust"
	auditActionProfileImport = "connection_profile.import"
)

// profileSecretMu makes the exists-then-write of an imported credential one step.
var profileSecretMu sync.Mutex

// sealWorkFactor lets tests lower the scrypt cost; zero keeps the library default.
var sealWorkFactor = 0

type connectionProfileStore interface {
	CreateConnectionProfile(ctx context.Context, p store.ConnectionProfile) error
	UpdateConnectionProfile(ctx context.Context, p store.ConnectionProfile) error
	GetConnectionProfile(ctx context.Context, id string) (store.ConnectionProfile, error)
	ListConnectionProfiles(ctx context.Context) ([]store.ConnectionProfile, error)
	DeleteConnectionProfile(ctx context.Context, id string) error
	SaveTrustedInstance(ctx context.Context, t store.TrustedInstance) error
	GetTrustedInstance(ctx context.Context, keyID string) (store.TrustedInstance, error)
	ListTrustedInstances(ctx context.Context) ([]store.TrustedInstance, error)
	DeleteTrustedInstance(ctx context.Context, keyID string) error
}

type connectionProfileWire struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	Host             string            `json:"host,omitempty"`
	Port             int               `json:"port"`
	User             string            `json:"user,omitempty"`
	HostKey          string            `json:"hostKeyFingerprint,omitempty"`
	Labels           map[string]string `json:"labels"`
	Provider         string            `json:"provider"`
	AccountID        string            `json:"accountId,omitempty"`
	MachineID        string            `json:"machineId,omitempty"`
	CredentialName   string            `json:"credentialName,omitempty"`
	CredentialStatus string            `json:"credentialStatus,omitempty"`
	Holder           string            `json:"holder,omitempty"`
	HeldBy           string            `json:"heldBy,omitempty"`
	NodeID           string            `json:"nodeId,omitempty"`
	CreatedAt        time.Time         `json:"createdAt"`
	UpdatedAt        time.Time         `json:"updatedAt"`
}

type profilePatchRequest struct {
	Name           *string            `json:"name"`
	Host           *string            `json:"host"`
	Port           *int               `json:"port"`
	User           *string            `json:"user"`
	HostKey        *string            `json:"hostKeyFingerprint"`
	Labels         *map[string]string `json:"labels"`
	Provider       *string            `json:"provider"`
	AccountID      *string            `json:"accountId"`
	MachineID      *string            `json:"machineId"`
	CredentialName *string            `json:"credentialName"`
	StepUp         *stepUpProof       `json:"step_up,omitempty"`
}

func (rt *Router) profileStore(w http.ResponseWriter) (connectionProfileStore, bool) {
	// ref: 6868c958c98a
	ps, ok := rt.apps.(connectionProfileStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "connection profiles are not available on this store")
		return nil, false
	}
	return ps, true
}

func (rt *Router) profileLimit(ctx context.Context, key string) int {
	if rt.runtimeSettings == nil {
		return runtimesettings.ClampLimit(key, 0)
	}
	return rt.runtimeSettings.Limit(ctx, key)
}

// profileHumanOnly refuses agent tokens and pinned sessions; trust and sealed export need a person.
func (rt *Router) profileHumanOnly(w http.ResponseWriter, r *http.Request, what string) bool {
	if rt.callerIsAgent(r) {
		writeError(w, http.StatusForbidden, "agents cannot "+what+", a person must")
		return false
	}
	if _, pinned := rt.currentPinnedSession(r); pinned {
		writeError(w, http.StatusForbidden, "a session link cannot "+what)
		return false
	}
	return true
}

func (rt *Router) ownKeyID() string {
	if rt.anchorKey == nil {
		return ""
	}
	return rt.anchorKey.KeyID
}

func (rt *Router) profileWire(ctx context.Context, p store.ConnectionProfile, linkedNodes map[string]string) connectionProfileWire {
	w := connectionProfileWire{
		ID: p.ID, Name: p.Name, Host: p.Host, Port: p.Port, User: p.User, HostKey: p.HostKey, Labels: p.Labels, Provider: p.Provider,
		AccountID: p.AccountID, MachineID: p.MachineID, CredentialName: p.CredentialName, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
	if w.Labels == nil {
		w.Labels = map[string]string{}
	}
	if p.CredentialName != "" && rt.nodeProviderSecrets != nil {
		w.CredentialStatus = "missing"
		if ok, err := rt.nodeProviderSecrets.Exists(ctx, profileCredentialService+p.CredentialName, profileCredentialEnv); err == nil && ok {
			w.CredentialStatus = "stored"
		}
	}
	switch {
	case p.Holder != "" && p.Holder != rt.ownKeyID():
		w.Holder, w.HeldBy = p.Holder, profileHeldRemote
	case linkedNodes[p.ID] != "":
		w.Holder, w.HeldBy, w.NodeID = rt.ownKeyID(), profileHeldThis, linkedNodes[p.ID]
	}
	return w
}

// profileNodeLinks maps a profile id to the node it is linked to on this install.
func (rt *Router) profileNodeLinks(ctx context.Context) map[string]string {
	out := map[string]string{}
	if ls, ok := rt.apps.(providerPoolStore); ok {
		if links, err := ls.ListNodeProviderLinks(ctx, ""); err == nil {
			for _, l := range links {
				if l.ProfileID != "" {
					out[l.ProfileID] = l.NodeID
				}
			}
		}
	}
	return out
}

func profileStoreFrom(p connprofile.Profile) store.ConnectionProfile {
	return store.ConnectionProfile{Name: p.Name, Host: p.Host, Port: p.Port, User: p.User, HostKey: p.HostKey, Labels: p.Labels,
		Provider: p.Provider, AccountID: p.AccountID, MachineID: p.MachineID, CredentialName: p.CredentialName}
}

func profileSpecFrom(p store.ConnectionProfile) connprofile.Profile {
	return connprofile.Profile{Name: p.Name, Host: p.Host, Port: p.Port, User: p.User, HostKey: p.HostKey, Labels: p.Labels,
		Provider: p.Provider, AccountID: p.AccountID, MachineID: p.MachineID, CredentialName: p.CredentialName}
}

// handleListConnectionProfiles lists connection profiles with their credential status and which instance holds each node.
func (rt *Router) handleListConnectionProfiles(w http.ResponseWriter, r *http.Request) {
	ps, ok := rt.profileStore(w)
	if !ok {
		return
	}
	rows, err := ps.ListConnectionProfiles(r.Context())
	if err != nil {
		rt.internalError(w, "api: list connection profiles failed", err)
		return
	}
	links := rt.profileNodeLinks(r.Context())
	out := make([]connectionProfileWire, 0, len(rows))
	for _, p := range rows {
		out = append(out, rt.profileWire(r.Context(), p, links))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetConnectionProfile returns one connection profile.
func (rt *Router) handleGetConnectionProfile(w http.ResponseWriter, r *http.Request) {
	ps, ok := rt.profileStore(w)
	if !ok {
		return
	}
	p, err := ps.GetConnectionProfile(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrConnectionProfileNotFound) {
		writeError(w, http.StatusNotFound, "connection profile not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get connection profile failed", err)
		return
	}
	writeJSON(w, http.StatusOK, rt.profileWire(r.Context(), p, rt.profileNodeLinks(r.Context())))
}

// handleCreateConnectionProfile creates a connection profile; any secret shaped field is refused.
func (rt *Router) handleCreateConnectionProfile(w http.ResponseWriter, r *http.Request) {
	ps, ok := rt.profileStore(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[connprofile.Profile](w, r, 1<<16, decodeStrict())
	if !ok {
		return
	}
	if err := req.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	p := profileStoreFrom(req)
	id, err := store.NewConnectionProfileID()
	if err != nil {
		rt.internalError(w, "api: connection profile id failed", err)
		return
	}
	p.ID = id
	if err := ps.CreateConnectionProfile(r.Context(), p); err != nil {
		if errors.Is(err, store.ErrConnectionProfileExists) {
			writeError(w, http.StatusConflict, "a connection profile with that name already exists")
			return
		}
		rt.internalError(w, "api: create connection profile failed", err)
		return
	}
	saved, err := ps.GetConnectionProfile(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: read connection profile failed", err)
		return
	}
	writeJSON(w, http.StatusCreated, rt.profileWire(r.Context(), saved, nil))
}

// handlePatchConnectionProfile changes the fields sent on a connection profile.
func (rt *Router) handlePatchConnectionProfile(w http.ResponseWriter, r *http.Request) {
	ps, ok := rt.profileStore(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[profilePatchRequest](w, r, 1<<16, decodeStrict())
	if !ok {
		return
	}
	if req.HostKey != nil {
		if !rt.profileHumanOnly(w, r, "change a host key fingerprint") {
			return
		}
		if _, ok := rt.stepUpOwner(w, r, req.StepUp, profileStepUpApp, "change a host key fingerprint", "host key change"); !ok {
			return
		}
	}
	cur, err := ps.GetConnectionProfile(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrConnectionProfileNotFound) {
		writeError(w, http.StatusNotFound, "connection profile not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get connection profile failed", err)
		return
	}
	spec := profileSpecFrom(cur)
	setStr := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	setStr(&spec.Name, req.Name)
	setStr(&spec.Host, req.Host)
	setStr(&spec.User, req.User)
	setStr(&spec.HostKey, req.HostKey)
	setStr(&spec.Provider, req.Provider)
	setStr(&spec.AccountID, req.AccountID)
	setStr(&spec.MachineID, req.MachineID)
	setStr(&spec.CredentialName, req.CredentialName)
	if req.Port != nil {
		spec.Port = *req.Port
	}
	if req.Labels != nil {
		spec.Labels = *req.Labels
	}
	if err := spec.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	next := profileStoreFrom(spec)
	next.ID = cur.ID
	if err := ps.UpdateConnectionProfile(r.Context(), next); err != nil {
		if errors.Is(err, store.ErrConnectionProfileExists) {
			writeError(w, http.StatusConflict, "a connection profile with that name already exists")
			return
		}
		rt.internalError(w, "api: update connection profile failed", err)
		return
	}
	saved, err := ps.GetConnectionProfile(r.Context(), cur.ID)
	if err != nil {
		rt.internalError(w, "api: read connection profile failed", err)
		return
	}
	writeJSON(w, http.StatusOK, rt.profileWire(r.Context(), saved, rt.profileNodeLinks(r.Context())))
}

// handleDeleteConnectionProfile removes a connection profile.
func (rt *Router) handleDeleteConnectionProfile(w http.ResponseWriter, r *http.Request) {
	ps, ok := rt.profileStore(w)
	if !ok {
		return
	}
	if err := ps.DeleteConnectionProfile(r.Context(), r.PathValue("id")); err != nil {
		if errors.Is(err, store.ErrConnectionProfileNotFound) {
			writeError(w, http.StatusNotFound, "connection profile not found")
			return
		}
		rt.internalError(w, "api: delete connection profile failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// profileSigning returns the install signer and public key, or writes the refusal.
func (rt *Router) profileSigning(w http.ResponseWriter) (signed.Signer, string, bool) {
	if rt.receiptSigner == nil || rt.anchorKey == nil {
		writeError(w, http.StatusServiceUnavailable, "this install has no signing key yet, so it cannot sign a bundle")
		return nil, "", false
	}
	return rt.receiptSigner, rt.anchorKey.PublicKey, true
}

func (rt *Router) selectProfiles(ctx context.Context, ps connectionProfileStore, names []string) ([]connprofile.Profile, error) {
	rows, err := ps.ListConnectionProfiles(ctx)
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" {
			want[n] = true
		}
	}
	var out []connprofile.Profile
	for _, p := range rows {
		if len(want) == 0 || want[p.Name] {
			out = append(out, profileSpecFrom(p))
		}
	}
	return out, nil
}

func (rt *Router) auditProfileEvent(r *http.Request, action string, detail map[string]string) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	a := rt.accessActor(r)
	body, _ := json.Marshal(detail)
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name, Ability: AbilityRoot, Method: auditMethodEvent,
		Path: r.URL.Path, StatusCode: http.StatusOK, CreatedAt: store.FormatAuditTime(time.Now()), Action: action, Detail: string(body),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: connection profile audit save failed", "action", action)
	}
}

// handleExportConnectionProfiles returns the profiles as a signed bundle with no secret values; ?names= narrows it.
func (rt *Router) handleExportConnectionProfiles(w http.ResponseWriter, r *http.Request) {
	ps, ok := rt.profileStore(w)
	if !ok {
		return
	}
	sg, pub, ok := rt.profileSigning(w)
	if !ok {
		return
	}
	profiles, err := rt.selectProfiles(r.Context(), ps, strings.Split(r.URL.Query().Get("names"), ","))
	if err != nil {
		rt.internalError(w, "api: export connection profiles failed", err)
		return
	}
	b, err := signed.Build(sg, pub, profiles, time.Now(), rt.profileLimit(r.Context(), runtimesettings.KeyProfileBundleMaxBytes))
	if err != nil {
		writeProfileBuildError(w, err)
		return
	}
	rt.auditProfileEvent(r, auditActionProfileExport, map[string]string{"profiles": strconv.Itoa(len(profiles)), "sealed": "no"})
	writeJSON(w, http.StatusOK, b)
}

func writeProfileBuildError(w http.ResponseWriter, err error) {
	if errors.Is(err, signed.ErrTooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "the bundle is larger than the allowed size")
		return
	}
	writeError(w, http.StatusBadRequest, err.Error())
}

type sealedExportRequest struct {
	Passphrase string       `json:"passphrase"`
	Names      []string     `json:"names"`
	StepUp     *stepUpProof `json:"step_up,omitempty"`
}

// handleExportSealedConnectionProfiles returns a passphrase encrypted bundle that also carries the named credentials; needs a fresh step-up.
func (rt *Router) handleExportSealedConnectionProfiles(w http.ResponseWriter, r *http.Request) {
	if !rt.profileHumanOnly(w, r, "export a sealed bundle") {
		return
	}
	ps, ok := rt.profileStore(w)
	if !ok {
		return
	}
	sg, pub, ok := rt.profileSigning(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[sealedExportRequest](w, r, 1<<16)
	if !ok {
		return
	}
	minLen := rt.profileLimit(r.Context(), runtimesettings.KeyProfilePassphraseMinLength)
	if len(req.Passphrase) < minLen {
		writeError(w, http.StatusBadRequest, "the passphrase is too short, it needs at least "+strconv.Itoa(minLen)+" characters")
		return
	}
	if _, ok := rt.stepUpOwner(w, r, req.StepUp, profileStepUpApp, "export a sealed connection profile bundle", "sealed export"); !ok {
		return
	}
	profiles, err := rt.selectProfiles(r.Context(), ps, req.Names)
	if err != nil {
		rt.internalError(w, "api: export connection profiles failed", err)
		return
	}
	maxBytes := rt.profileLimit(r.Context(), runtimesettings.KeyProfileBundleMaxBytes)
	b, err := signed.Build(sg, pub, profiles, time.Now(), maxBytes)
	if err != nil {
		writeProfileBuildError(w, err)
		return
	}
	secrets := rt.profileSecretsFor(r.Context(), profiles)
	data, err := signed.Seal(req.Passphrase, minLen, signed.SealedPayload{Bundle: b, Secrets: secrets}, maxBytes, sealWorkFactor)
	if err != nil {
		writeProfileBuildError(w, err)
		return
	}
	rt.auditProfileEvent(r, auditActionProfileExport, map[string]string{"profiles": strconv.Itoa(len(profiles)), "sealed": "yes", "secrets": strconv.Itoa(len(secrets))})
	writeJSON(w, http.StatusOK, map[string]any{"sealed": string(data), "keyId": b.KeyID, "profiles": len(profiles), "secrets": len(secrets)})
}

// profileSecretsFor reads the stored value of every credential name the profiles reference.
func (rt *Router) profileSecretsFor(ctx context.Context, profiles []connprofile.Profile) map[string]string {
	out := map[string]string{}
	if rt.nodeProviderSecrets == nil {
		return out
	}
	for _, p := range profiles {
		if p.CredentialName == "" {
			continue
		}
		if ok, err := rt.nodeProviderSecrets.Exists(ctx, profileCredentialService+p.CredentialName, profileCredentialEnv); err != nil || !ok {
			continue
		}
		if v, err := rt.nodeProviderSecrets.Resolve(ctx, profileCredentialService+p.CredentialName, profileCredentialEnv); err == nil {
			out[p.CredentialName] = v
		}
	}
	return out
}

type profileSignatureWire struct {
	Status      string `json:"status"`
	KeyID       string `json:"keyId"`
	InstallID   string `json:"installId,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Label       string `json:"label,omitempty"`
}

type profileImportRequest struct {
	Bundle     json.RawMessage `json:"bundle"`
	Sealed     string          `json:"sealed"`
	Passphrase string          `json:"passphrase"`
	TrustKeyID string          `json:"trustKeyId"`
	Label      string          `json:"label"`
	Overwrite  bool            `json:"overwrite"`
	StepUp     *stepUpProof    `json:"step_up,omitempty"`
}

type profileImportResult struct {
	Imported      bool                 `json:"imported"`
	Signature     profileSignatureWire `json:"signature"`
	Created       []string             `json:"created"`
	Updated       []string             `json:"updated"`
	Skipped       []string             `json:"skipped"`
	Preview       []string             `json:"preview,omitempty"`
	SecretsStored []string             `json:"secretsStored"`
}

// verifyProfileBundle decides how far the signer is trusted. It never trusts the carried key on its own.
func (rt *Router) verifyProfileBundle(ctx context.Context, ps connectionProfileStore, b signed.Signed) (profileSignatureWire, ed25519.PublicKey) {
	sig := profileSignatureWire{KeyID: b.KeyID, InstallID: b.InstallID, Fingerprint: b.Fingerprint()}
	carried, err := b.PublicKeyBytes()
	if err != nil {
		sig.Status = "invalid"
		return sig, nil
	}
	if b.KeyID == rt.ownKeyID() && rt.anchorKey != nil {
		if raw, derr := base64.StdEncoding.DecodeString(rt.anchorKey.PublicKey); derr == nil && len(raw) == ed25519.PublicKeySize {
			if b.Verify(ed25519.PublicKey(raw)) != nil {
				sig.Status = "invalid"
				return sig, nil
			}
			sig.Status = "self"
			return sig, ed25519.PublicKey(raw)
		}
	}
	if t, terr := ps.GetTrustedInstance(ctx, b.KeyID); terr == nil {
		raw, derr := base64.StdEncoding.DecodeString(t.PublicKey)
		if derr != nil || len(raw) != ed25519.PublicKeySize || b.Verify(ed25519.PublicKey(raw)) != nil {
			sig.Status = "invalid"
			return sig, nil
		}
		sig.Status, sig.Label = "trusted", t.Label
		return sig, ed25519.PublicKey(raw)
	}
	if b.Verify(carried) != nil {
		sig.Status = "invalid"
		return sig, nil
	}
	sig.Status = "untrusted"
	return sig, carried
}

// handleImportConnectionProfiles verifies a bundle signature against trusted instances and creates or updates profiles.
func (rt *Router) handleImportConnectionProfiles(w http.ResponseWriter, r *http.Request) {
	ps, ok := rt.profileStore(w)
	if !ok {
		return
	}
	maxBytes := rt.profileLimit(r.Context(), runtimesettings.KeyProfileBundleMaxBytes)
	// The request wraps the bundle, so allow some slack over the bundle cap for the envelope.
	req, ok := decodeJSON[profileImportRequest](w, r, int64(maxBytes)+1<<16)
	if !ok {
		return
	}
	var b signed.Signed
	var secrets map[string]string
	switch {
	case req.Sealed != "":
		if !rt.profileHumanOnly(w, r, "import a sealed bundle") {
			return
		}
		p, err := signed.Open(req.Passphrase, []byte(req.Sealed), maxBytes)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, signed.ErrTooLarge) {
				status = http.StatusRequestEntityTooLarge
			}
			writeError(w, status, err.Error())
			return
		}
		b, secrets = p.Bundle, p.Secrets
	case len(req.Bundle) > 0:
		parsed, err := signed.Parse(req.Bundle, maxBytes)
		if err != nil {
			writeProfileBuildError(w, err)
			return
		}
		b = parsed
	default:
		writeError(w, http.StatusBadRequest, "send a bundle or a sealed bundle")
		return
	}
	sig, _ := rt.verifyProfileBundle(r.Context(), ps, b)
	trusting := false
	res := profileImportResult{Signature: sig, Created: []string{}, Updated: []string{}, Skipped: []string{}, SecretsStored: []string{}}
	if sig.Status == "invalid" {
		writeError(w, http.StatusBadRequest, "the bundle signature does not verify")
		return
	}
	profiles, err := b.Profiles()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if sig.Status == "untrusted" {
		if req.TrustKeyID != b.KeyID {
			for _, p := range profiles {
				res.Preview = append(res.Preview, p.Name)
			}
			writeJSON(w, http.StatusOK, res)
			return
		}
		if !rt.profileHumanOnly(w, r, "trust another instance") {
			return
		}
		trusting = true
	}
	// One step-up covers both the trust write and any credential values, before anything is written.
	if trusting || len(secrets) > 0 {
		if _, ok := rt.stepUpOwner(w, r, req.StepUp, profileStepUpApp, "import connection profiles that trust a key or carry credentials", "profile import"); !ok {
			return
		}
	}
	if trusting {
		if err := ps.SaveTrustedInstance(r.Context(), store.TrustedInstance{KeyID: b.KeyID, PublicKey: b.PublicKey, Label: trimLabel(req.Label), AddedBy: rt.accessActor(r).name}); err != nil {
			rt.internalError(w, "api: trust instance failed", err)
			return
		}
		res.Signature.Status = "trusted"
	}
	if err := rt.applyImportedProfiles(r.Context(), ps, profiles, req.Overwrite, &res); err != nil {
		rt.internalError(w, "api: import connection profiles failed", err)
		return
	}
	changed := map[string]bool{}
	for _, n := range append(append([]string{}, res.Created...), res.Updated...) {
		changed[n] = true
	}
	var carrying []connprofile.Profile
	for _, p := range profiles {
		if changed[p.Name] {
			carrying = append(carrying, p)
		}
	}
	rt.storeImportedSecrets(r.Context(), carrying, secrets, &res)
	if trusting {
		rt.auditProfileEvent(r, auditActionProfileTrust, map[string]string{"keyId": b.KeyID, "fingerprint": b.Fingerprint(), "credentials": strings.Join(res.SecretsStored, ",")})
	} else if len(res.SecretsStored) > 0 {
		rt.auditProfileEvent(r, auditActionProfileImport, map[string]string{"keyId": b.KeyID, "fingerprint": b.Fingerprint(), "credentials": strings.Join(res.SecretsStored, ",")})
	}
	res.Imported = true
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) applyImportedProfiles(ctx context.Context, ps connectionProfileStore, profiles []connprofile.Profile, overwrite bool, res *profileImportResult) error {
	existing, err := ps.ListConnectionProfiles(ctx)
	if err != nil {
		return err
	}
	byName := map[string]store.ConnectionProfile{}
	for _, p := range existing {
		byName[p.Name] = p
	}
	for _, p := range profiles {
		next := profileStoreFrom(p)
		cur, has := byName[p.Name]
		switch {
		case !has:
			id, err := store.NewConnectionProfileID()
			if err != nil {
				return err
			}
			next.ID = id
			if err := ps.CreateConnectionProfile(ctx, next); err != nil {
				return err
			}
			res.Created = append(res.Created, p.Name)
		case overwrite:
			// A host or host key swap would silently redirect the profile, so it stays a manual change.
			if cur.Host != next.Host || cur.HostKey != next.HostKey {
				res.Skipped = append(res.Skipped, p.Name)
				continue
			}
			next.ID = cur.ID
			if err := ps.UpdateConnectionProfile(ctx, next); err != nil {
				return err
			}
			res.Updated = append(res.Updated, p.Name)
		default:
			res.Skipped = append(res.Skipped, p.Name)
		}
	}
	return nil
}

// storeImportedSecrets writes a carried value only for a credential name an imported profile uses, and never over one that exists.
func (rt *Router) storeImportedSecrets(ctx context.Context, profiles []connprofile.Profile, secrets map[string]string, res *profileImportResult) {
	if rt.nodeProviderSecrets == nil || len(secrets) == 0 {
		return
	}
	for _, p := range profiles {
		v, has := secrets[p.CredentialName]
		if p.CredentialName == "" || !has || v == "" {
			continue
		}
		svc := profileCredentialService + p.CredentialName
		profileSecretMu.Lock()
		stored := false
		if ok, err := rt.nodeProviderSecrets.Exists(ctx, svc, profileCredentialEnv); err == nil && !ok {
			stored = rt.nodeProviderSecrets.SetValue(ctx, svc, profileCredentialEnv, v) == nil
		}
		profileSecretMu.Unlock()
		if stored {
			res.SecretsStored = append(res.SecretsStored, p.CredentialName)
		}
	}
}

func trimLabel(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}

type trustedInstanceWire struct {
	KeyID       string    `json:"keyId"`
	Fingerprint string    `json:"fingerprint"`
	Label       string    `json:"label"`
	AddedBy     string    `json:"addedBy"`
	CreatedAt   time.Time `json:"createdAt"`
}

type trustedInstancesResponse struct {
	Self    *trustedInstanceWire  `json:"self,omitempty"`
	Trusted []trustedInstanceWire `json:"trusted"`
}

func trustedWire(t store.TrustedInstance) trustedInstanceWire {
	w := trustedInstanceWire{KeyID: t.KeyID, Label: t.Label, AddedBy: t.AddedBy, CreatedAt: t.CreatedAt}
	if raw, err := base64.StdEncoding.DecodeString(t.PublicKey); err == nil && len(raw) == ed25519.PublicKeySize {
		w.Fingerprint = edsig.FingerprintOf(ed25519.PublicKey(raw))
	}
	return w
}

// handleListTrustedInstances lists the instance keys whose bundles this install accepts, plus its own key.
func (rt *Router) handleListTrustedInstances(w http.ResponseWriter, r *http.Request) {
	ps, ok := rt.profileStore(w)
	if !ok {
		return
	}
	rows, err := ps.ListTrustedInstances(r.Context())
	if err != nil {
		rt.internalError(w, "api: list trusted instances failed", err)
		return
	}
	out := trustedInstancesResponse{Trusted: make([]trustedInstanceWire, 0, len(rows))}
	for _, t := range rows {
		out.Trusted = append(out.Trusted, trustedWire(t))
	}
	if rt.anchorKey != nil {
		out.Self = &trustedInstanceWire{KeyID: rt.anchorKey.KeyID, Fingerprint: rt.anchorKey.Fingerprint, Label: "this instance"}
	}
	writeJSON(w, http.StatusOK, out)
}

type trustInstanceRequest struct {
	KeyID     string       `json:"keyId"`
	PublicKey string       `json:"publicKey"`
	Label     string       `json:"label"`
	StepUp    *stepUpProof `json:"step_up,omitempty"`
}

// handleAddTrustedInstance pins another instance public key as trusted.
func (rt *Router) handleAddTrustedInstance(w http.ResponseWriter, r *http.Request) {
	if !rt.profileHumanOnly(w, r, "change trusted instances") {
		return
	}
	ps, ok := rt.profileStore(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[trustInstanceRequest](w, r, 1<<12, decodeStrict())
	if !ok {
		return
	}
	if _, ok := rt.stepUpOwner(w, r, req.StepUp, profileStepUpApp, "trust another instance", "instance trust"); !ok {
		return
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(req.PublicKey))
	if err != nil || len(raw) != ed25519.PublicKeySize {
		writeError(w, http.StatusBadRequest, "publicKey must be a base64 ed25519 public key")
		return
	}
	keyID := edsig.KeyIDOf(ed25519.PublicKey(raw))
	if req.KeyID != "" && req.KeyID != keyID {
		writeError(w, http.StatusBadRequest, "keyId does not match the public key")
		return
	}
	t := store.TrustedInstance{KeyID: keyID, PublicKey: base64.StdEncoding.EncodeToString(raw), Label: trimLabel(req.Label), AddedBy: rt.accessActor(r).name}
	if err := ps.SaveTrustedInstance(r.Context(), t); err != nil {
		rt.internalError(w, "api: trust instance failed", err)
		return
	}
	rt.auditProfileEvent(r, auditActionProfileTrust, map[string]string{"keyId": keyID, "fingerprint": edsig.FingerprintOf(ed25519.PublicKey(raw)), "credentials": ""})
	saved, err := ps.GetTrustedInstance(r.Context(), keyID)
	if err != nil {
		rt.internalError(w, "api: read trusted instance failed", err)
		return
	}
	writeJSON(w, http.StatusCreated, trustedWire(saved))
}

// handleDeleteTrustedInstance stops trusting an instance key.
func (rt *Router) handleDeleteTrustedInstance(w http.ResponseWriter, r *http.Request) {
	if !rt.profileHumanOnly(w, r, "change trusted instances") {
		return
	}
	ps, ok := rt.profileStore(w)
	if !ok {
		return
	}
	if err := ps.DeleteTrustedInstance(r.Context(), r.PathValue("key_id")); err != nil {
		if errors.Is(err, store.ErrTrustedInstanceNotFound) {
			writeError(w, http.StatusNotFound, "trusted instance not found")
			return
		}
		rt.internalError(w, "api: delete trusted instance failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
