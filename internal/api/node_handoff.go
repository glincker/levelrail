package api

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/connprofile/signed"
	"github.com/glincker/levelrail/internal/providerpool"
	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	auditActionNodeRelease    = "node.release"
	auditActionNodeClaim      = "node.claim"
	auditActionNodeClaimForce = "node.claim_force"
	auditActionNodeClaimDone  = "node.claim_finished"
	auditActionNodeReleaseErr = "node.release_failed"
	auditActionNodeClaimStall = "node.claim_unfinished"
)

// forceClaimWarning is returned with every force claim, since nothing proves the old instance stopped.
const forceClaimWarning = "Claimed without a release record. Nothing proves the old instance stopped managing this machine. Its agent is refused anyway because its certificate chains to the old CA, but check that the old instance no longer holds the machine."

var handoffKeyIDRe = regexp.MustCompile(`^[0-9a-f]{8,64}$`)

// nodeHandoffStore is the store surface of release and claim; a store without it cannot hand nodes over.
type nodeHandoffStore interface {
	GetNodeProviderLink(ctx context.Context, nodeID string) (store.NodeProviderLink, error)
	SaveNodeProviderLink(ctx context.Context, l store.NodeProviderLink) error
	DeleteNodeProviderLink(ctx context.Context, nodeID string) (bool, error)
	SetConnectionProfileHolder(ctx context.Context, id, holder string) error
	UseReleaseRecordHash(ctx context.Context, hash string) (bool, error)
}

// releaseLocks holds one mutex per node so two releases of the same node never interleave.
var releaseLocks sync.Map

func lockRelease(nodeID string) func() {
	// ref: d7048760b02b
	m, _ := releaseLocks.LoadOrStore(nodeID, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func (rt *Router) handoffStore(w http.ResponseWriter) (nodeHandoffStore, bool) {
	hs, ok := rt.apps.(nodeHandoffStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "node handoff is not available on this store")
		return nil, false
	}
	return hs, true
}

// releaseTTL reads the live setting, falling back to the registered default when settings are not wired.
func (rt *Router) releaseTTL(ctx context.Context) time.Duration {
	if rt.runtimeSettings != nil {
		if d := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyNodeReleaseTTL); d > 0 {
			return d
		}
	}
	for _, d := range runtimesettings.Definitions() {
		if d.Key == runtimesettings.KeyNodeReleaseTTL {
			v, _ := runtimesettings.ParseDuration(d.Default)
			return v
		}
	}
	return 0
}

func (rt *Router) auditHandoff(ctx context.Context, act accessActor, path, action string, detail map[string]string) bool {
	if rt.auditLog == nil {
		return true
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return false
	}
	body, _ := json.Marshal(detail)
	entry := store.AuditEntry{
		ID: id, ActorType: act.kind, ActorID: act.id, ActorName: act.name, Ability: AbilityRoot, Method: auditMethodEvent,
		Path: path, StatusCode: http.StatusOK, CreatedAt: store.FormatAuditTime(time.Now()), Action: action, Detail: string(body),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(ctx), entry); err != nil {
		rt.logger.Warn("api: node handoff audit save failed", "action", action)
		return false
	}
	return true
}

type nodeReleaseRequest struct {
	ToKeyID string `json:"to_key_id"`
	// Confirm is the node name typed by the caller.
	Confirm string `json:"confirm"`
}

type nodeReleaseResponse struct {
	Record     signed.Release `json:"record"`
	NodeID     string         `json:"node_id"`
	ProfileID  string         `json:"profile_id"`
	ToKeyID    string         `json:"to_key_id"`
	ExpiresAt  string         `json:"expires_at"`
	KeyRemoved bool           `json:"key_removed"`
	Warnings   []string       `json:"warnings,omitempty"`
}

// releaseProfile finds the connection profile that describes the node's machine.
func (rt *Router) releaseProfile(ctx context.Context, ps connectionProfileStore, link store.NodeProviderLink) (store.ConnectionProfile, bool) {
	if link.ProfileID != "" {
		if p, err := ps.GetConnectionProfile(ctx, link.ProfileID); err == nil {
			return p, true
		}
	}
	rows, err := ps.ListConnectionProfiles(ctx)
	if err != nil {
		return store.ConnectionProfile{}, false
	}
	for _, p := range rows {
		if p.Provider == link.Provider && p.MachineID != "" && p.MachineID == link.MachineID {
			return p, true
		}
	}
	return store.ConnectionProfile{}, false
}

// releaseDrain runs the existing drain path in process and reports whether it was accepted.
func (rt *Router) releaseDrain(r *http.Request, id string) (int, string) {
	req := r.Clone(r.Context())
	req.Method = http.MethodPost
	req.URL.RawQuery = ""
	req.Body = http.NoBody
	req.ContentLength = 0
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	rt.handleDrainNode(rec, req)
	return rec.Code, strings.TrimSpace(rec.Body.String())
}

// nodeHasWorkloads is true while any service or database is still placed on the node.
func (rt *Router) nodeHasWorkloads(ctx context.Context, id string) (bool, error) {
	svcs, err := rt.apps.ListDesiredServicesByNode(ctx, id)
	if err != nil {
		return false, err
	}
	if len(svcs) > 0 {
		return true, nil
	}
	dbs, err := rt.databases.ListDesiredDatabasesByNode(ctx, id)
	return len(dbs) > 0, err
}

// releaseDropKey takes this install's adoption key off the machine when the provider supports it.
func (rt *Router) releaseDropKey(ctx context.Context, link store.NodeProviderLink) (bool, string) {
	st, ok := rt.cloudAcctStore()
	pa := rt.providerAdoption()
	if !ok || pa == nil || link.AccountID == "" {
		return false, ""
	}
	acct, err := st.GetCloudAccount(ctx, link.AccountID)
	if err != nil {
		return false, "The adoption key was not removed because the cloud account is gone."
	}
	mgr, err := rt.poolManager(ctx, acct)
	if err != nil {
		return false, "The adoption key was not removed: " + err.Error()
	}
	ki, ok := mgr.(provision.KeyInstaller)
	if !ok {
		return false, ""
	}
	pub, err := pa.ad.Keys.PublicKey(ctx)
	if err != nil {
		return false, ""
	}
	have, err := ki.ListSSHKeys(ctx, link.MachineID)
	if err != nil {
		return false, "The adoption key could not be checked at the provider, remove it by hand if it is there."
	}
	for _, k := range have {
		f, g := strings.Fields(k.Key), strings.Fields(pub)
		if len(f) >= 2 && len(g) >= 2 && f[0] == g[0] && f[1] == g[1] {
			if err := ki.RemoveSSHKey(ctx, link.MachineID, pub); err != nil {
				return false, "The adoption key could not be removed from the machine, remove it by hand."
			}
			return true, ""
		}
	}
	return false, ""
}

// handleReleaseNode hands a node to another instance: it cordons and drains the node, revokes its
// certificate, clears the provider link and returns a signed record the receiving instance claims.
func (rt *Router) handleReleaseNode(w http.ResponseWriter, r *http.Request) {
	if !rt.profileHumanOnly(w, r, "release a node") {
		return
	}
	if !rt.adoptCallerIsPerson(r) {
		writeError(w, http.StatusForbidden, "only a signed in person can release a node")
		return
	}
	hs, ok := rt.handoffStore(w)
	if !ok {
		return
	}
	ps, ok := rt.profileStore(w)
	if !ok {
		return
	}
	signer, pubKey, ok := rt.profileSigning(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[nodeReleaseRequest](w, r, 1<<12, decodeStrict())
	if !ok {
		return
	}
	ctx := r.Context()
	id := r.PathValue("id")
	if rt.localNodeID != "" && id == rt.localNodeID {
		writeError(w, http.StatusBadRequest, "the node running the control plane cannot be released")
		return
	}
	node, err := rt.nodes.GetNode(ctx, id)
	if errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: release node: look up node failed", err)
		return
	}
	if req.Confirm != node.Name {
		writeError(w, http.StatusBadRequest, "send confirm set to the node name "+node.Name+" to release it")
		return
	}
	to := strings.TrimSpace(req.ToKeyID)
	if !handoffKeyIDRe.MatchString(to) {
		writeError(w, http.StatusBadRequest, "to_key_id must be the key id of the receiving instance")
		return
	}
	if to == rt.ownKeyID() {
		writeError(w, http.StatusBadRequest, "to_key_id is this instance, give the key id of the instance that takes the node")
		return
	}
	defer lockRelease(id)()
	link, err := hs.GetNodeProviderLink(ctx, id)
	if errors.Is(err, store.ErrNodeProviderLinkNotFound) {
		writeError(w, http.StatusConflict, "the node is not linked to a provider machine, so there is nothing to hand over")
		return
	} else if err != nil {
		rt.internalError(w, "api: release node: read link failed", err)
		return
	}
	profile, ok := rt.releaseProfile(ctx, ps, link)
	if !ok {
		writeError(w, http.StatusConflict, "create a connection profile for this machine first, the receiving instance claims the profile")
		return
	}
	machineID := link.MachineID
	ttl := rt.releaseTTL(ctx)
	if err := rt.nodes.SetNodeSchedulable(ctx, id, false); err != nil {
		rt.internalError(w, "api: release node: cordon failed", err)
		return
	}
	code, msg := rt.releaseDrain(r, id)
	if code != http.StatusOK && code != http.StatusAccepted && code != http.StatusMultiStatus {
		writeError(w, http.StatusConflict, "the node is cordoned but the drain was refused, fix that and release again: "+drainRefusal(msg))
		return
	}
	busy, err := rt.nodeHasWorkloads(ctx, id)
	if err != nil {
		rt.internalError(w, "api: release node: list workloads failed", err)
		return
	}
	if busy {
		writeError(w, http.StatusConflict, "the node is cordoned and still has workloads while the drain moves them, release again once it is empty")
		return
	}

	removed, warn := rt.releaseDropKey(ctx, link)
	// Deleting the link first makes a second release lose here with 409 before it can revoke anything.
	gone, err := hs.DeleteNodeProviderLink(ctx, id)
	if err != nil {
		rt.internalError(w, "api: release node: clear link failed", err)
		return
	}
	if !gone {
		writeError(w, http.StatusConflict, "the node was already released")
		return
	}
	detail := map[string]string{"node": node.Name, "to_key_id": to, "profile": profile.Name}
	if err := rt.nodes.RevokeNodeCert(ctx, id, time.Now()); err != nil {
		rt.auditHandoff(ctx, rt.accessActor(r), r.URL.Path, auditActionNodeReleaseErr, detail)
		rt.internalError(w, "api: release node: revoke cert failed", err)
		return
	}
	if rt.nodeCerts.sessions != nil {
		rt.nodeCerts.sessions.Disconnect(id)
	}
	rt.recordOperatorEvent(r, id, store.SecurityKindRevoke, "released_to_instance")
	if err := hs.SetConnectionProfileHolder(ctx, profile.ID, to); err != nil {
		rt.auditHandoff(ctx, rt.accessActor(r), r.URL.Path, auditActionNodeReleaseErr, detail)
		rt.internalError(w, "api: release node: set holder failed", err)
		return
	}
	rt.changes.Publish(changeNodes, id)
	rec, err := signed.BuildRelease(signer, pubKey, to, node.ID, node.Name, signed.MachineRef{
		Provider: link.Provider, MachineID: machineID, Host: profile.Host, Port: profile.Port, ProfileName: profile.Name,
	}, time.Now(), ttl)
	if err != nil {
		rt.auditHandoff(ctx, rt.accessActor(r), r.URL.Path, auditActionNodeReleaseErr, detail)
		rt.internalError(w, "api: release node: sign record failed", err)
		return
	}
	hash, _ := rec.Hash()
	rt.auditHandoff(ctx, rt.accessActor(r), r.URL.Path, auditActionNodeRelease, map[string]string{
		"node": node.Name, "to_key_id": to, "profile": profile.Name, "record_hash": hash, "key_removed": boolStr(removed),
	})
	body, _ := rec.Body()
	out := nodeReleaseResponse{Record: rec, NodeID: id, ProfileID: profile.ID, ToKeyID: to, ExpiresAt: body.ExpiresAt, KeyRemoved: removed}
	if warn != "" {
		out.Warnings = append(out.Warnings, warn)
	}
	writeJSON(w, http.StatusOK, out)
}

func drainRefusal(body string) string {
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(body), &e) == nil && e.Error != "" {
		return e.Error
	}
	return "see the drain endpoint for the reason"
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

type profileClaimRequest struct {
	adoptOptions
	Record *signed.Release `json:"record,omitempty"`
	Force  bool            `json:"force,omitempty"`
	// AcknowledgeOtherHolder confirms a force claim over a profile another instance still holds.
	AcknowledgeOtherHolder bool `json:"acknowledge_other_holder,omitempty"`
	// NodeName is the typed confirmation of a force claim and becomes the node name.
	NodeName string `json:"node_name,omitempty"`
}

type profileClaimResponse struct {
	Status   string                    `json:"status"`
	Job      *providerpool.Job         `json:"job,omitempty"`
	Result   *providerpool.AdoptResult `json:"result,omitempty"`
	Warnings []string                  `json:"warnings,omitempty"`
}

// claimTrustedKey returns the releasing instance key from the trusted list only, never from the record.
func (rt *Router) claimTrustedKey(ctx context.Context, ps connectionProfileStore, rec signed.Release) (ed25519.PublicKey, bool) {
	t, err := ps.GetTrustedInstance(ctx, rec.KeyID)
	if err != nil {
		return nil, false
	}
	raw, err := base64.StdEncoding.DecodeString(t.PublicKey)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, false
	}
	return ed25519.PublicKey(raw), true
}

// checkClaimRecord verifies a record for a profile and returns the node name it carries and its hash.
func (rt *Router) checkClaimRecord(w http.ResponseWriter, r *http.Request, ps connectionProfileStore, p store.ConnectionProfile, rec signed.Release) (string, string, bool) {
	if rec.KeyID == rt.ownKeyID() {
		writeError(w, http.StatusBadRequest, "this record was signed by this instance, a node is claimed by the other instance")
		return "", "", false
	}
	pub, ok := rt.claimTrustedKey(r.Context(), ps, rec)
	if !ok {
		writeError(w, http.StatusForbidden, "the releasing instance is not trusted here, add its key under trusted instances first")
		return "", "", false
	}
	if err := rec.Verify(pub); err != nil {
		writeError(w, http.StatusBadRequest, "the release record signature is not valid")
		return "", "", false
	}
	body, err := rec.Check(rt.ownKeyID(), time.Now())
	switch {
	case errors.Is(err, signed.ErrReleaseExpired):
		writeError(w, http.StatusGone, "the release record has expired, release the node again")
		return "", "", false
	case errors.Is(err, signed.ErrReleaseWrongKey):
		writeError(w, http.StatusForbidden, "the release record is addressed to a different instance")
		return "", "", false
	case err != nil:
		writeError(w, http.StatusBadRequest, "the release record is not valid")
		return "", "", false
	}
	if !body.Machine.Matches(p.Provider, p.MachineID, p.Host, p.Port) {
		writeError(w, http.StatusConflict, "the release record is for a different machine than this profile")
		return "", "", false
	}
	hash, err := rec.Hash()
	if err != nil {
		writeError(w, http.StatusBadRequest, "the release record is not valid")
		return "", "", false
	}
	return body.NodeName, hash, true
}

// handleClaimProfile takes over a released node: it checks the record, then runs the adoption flow
// for the machine. The host key must still be confirmed, and the record is spent once the install starts.
func (rt *Router) handleClaimProfile(w http.ResponseWriter, r *http.Request) {
	if !rt.profileHumanOnly(w, r, "claim a node") {
		return
	}
	pa, ok := rt.adoptGate(w, r)
	if !ok {
		return
	}
	hs, ok := rt.handoffStore(w)
	if !ok {
		return
	}
	ps, ok := rt.profileStore(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[profileClaimRequest](w, r, 1<<16, decodeStrict())
	if !ok {
		return
	}
	if req.Force == (req.Record != nil) {
		writeError(w, http.StatusBadRequest, "send either a release record or force with the node name")
		return
	}
	ctx := r.Context()
	p, err := ps.GetConnectionProfile(ctx, r.PathValue("id"))
	if errors.Is(err, store.ErrConnectionProfileNotFound) {
		writeError(w, http.StatusNotFound, "connection profile not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: claim: read profile failed", err)
		return
	}
	if p.AccountID == "" || p.MachineID == "" {
		writeError(w, http.StatusUnprocessableEntity, "the profile needs a cloud account and a machine id to be claimed, set them first")
		return
	}
	cs, ok := rt.cloudAcctStore()
	if !ok {
		writeError(w, http.StatusNotImplemented, "machine adoption is not available on this install")
		return
	}
	acct, err := cs.GetCloudAccount(ctx, p.AccountID)
	if err != nil {
		writeError(w, http.StatusNotFound, "the profile's cloud account is not connected here, connect it first")
		return
	}

	opts := req.adoptOptions
	var hash string
	var warnings []string
	action := auditActionNodeClaim
	if req.Force {
		name := strings.TrimSpace(req.NodeName)
		if name == "" || (opts.Name != "" && opts.Name != name) {
			writeError(w, http.StatusBadRequest, "force needs node_name, the name the node had on the old instance")
			return
		}
		if p.Holder != "" && p.Holder != rt.ownKeyID() && !req.AcknowledgeOtherHolder {
			writeError(w, http.StatusConflict, "another instance holds this profile, send acknowledge_other_holder true to take it anyway")
			return
		}
		if known := rt.knownNodeName(ctx, p); known != "" && known != name {
			writeError(w, http.StatusBadRequest, "node_name must be the recorded node name "+known)
			return
		}
		opts.Name = name
		warnings = append(warnings, forceClaimWarning)
		action = auditActionNodeClaimForce
	} else {
		name, h, ok := rt.checkClaimRecord(w, r, ps, p, *req.Record)
		if !ok {
			return
		}
		hash = h
		if opts.Name == "" {
			opts.Name = name
		}
	}
	m, err := pa.ad.Precheck(ctx, acct.ID, p.MachineID)
	if err != nil {
		rt.writeAdoptError(w, err, acct.ID)
		return
	}
	if !regionAllowed(acct, m.Region) {
		writeError(w, http.StatusForbidden, "the account may not use the region of this machine")
		return
	}
	areq, ok := rt.adoptRequestFor(w, r, acct, p.MachineID, opts.HostKey, opts)
	if !ok {
		return
	}
	act := rt.accessActor(r)
	audit := map[string]string{"profile": p.Name, "node": opts.Name, "forced": boolStr(req.Force)}
	if hash != "" {
		audit["record_hash"] = hash
	}
	if p.Holder != "" {
		audit["prior_holder"] = p.Holder
	}
	if opts.HostKey == "" {
		res, err := pa.ad.Adopt(ctx, areq)
		if err != nil {
			rt.writeAdoptError(w, err, acct.ID)
			return
		}
		writeJSON(w, http.StatusOK, profileClaimResponse{Status: res.Status, Result: &res, Warnings: warnings})
		return
	}
	if hash != "" {
		fresh, err := hs.UseReleaseRecordHash(ctx, hash)
		if err != nil {
			rt.internalError(w, "api: claim: mark record used failed", err)
			return
		}
		if !fresh {
			writeError(w, http.StatusConflict, "this release record was already used, release the node again")
			return
		}
	}
	// The audit entry comes first so a forced takeover is never untraceable.
	if !rt.auditHandoff(ctx, act, r.URL.Path, action, audit) && req.Force {
		writeError(w, http.StatusServiceUnavailable, "the audit entry could not be saved, so the forced claim was not started")
		return
	}
	job, err := pa.q.Submit(ctx, acct.ID, []providerpool.AdoptRequest{areq})
	if err != nil {
		rt.internalError(w, "api: claim: queue adoption failed", err)
		return
	}
	go rt.finishClaim(context.WithoutCancel(r.Context()), pa, job.ID, p.ID, act, r.URL.Path)
	writeJSON(w, http.StatusAccepted, profileClaimResponse{Status: job.State, Job: &job, Warnings: warnings})
}

// finishClaim waits for the adoption job, then links the node to the profile and makes this instance the holder.
func (rt *Router) finishClaim(ctx context.Context, pa *providerAdoption, jobID, profileID string, act accessActor, path string) {
	for {
		j, err := pa.q.Get(jobID)
		if err != nil {
			// The holder stays as it was; the user runs claim again. A boot reconcile of unfinished claims is a follow-up.
			rt.auditHandoff(ctx, act, path, auditActionNodeClaimStall, map[string]string{"profile_id": profileID, "job_id": jobID})
			return
		}
		if j.State == providerpool.JobDone || j.State == providerpool.JobCancelled {
			rt.completeClaim(ctx, j, profileID, act, path)
			return
		}
		time.Sleep(adoptEnrollPoll)
	}
}

func (rt *Router) completeClaim(ctx context.Context, j providerpool.Job, profileID string, act accessActor, path string) {
	hs, ok := rt.apps.(nodeHandoffStore)
	if !ok || len(j.Items) == 0 || j.Items[0].Result == nil || j.Items[0].Result.Status != providerpool.StatusAdopted {
		rt.auditHandoff(ctx, act, path, auditActionNodeClaimDone, map[string]string{"profile_id": profileID, "adopted": "false"})
		return
	}
	nodeID := j.Items[0].Result.NodeID
	if l, err := hs.GetNodeProviderLink(ctx, nodeID); err == nil {
		l.ProfileID = profileID
		if err := hs.SaveNodeProviderLink(ctx, l); err != nil {
			rt.logger.Warn("api: claim: link profile failed", "profile_id", profileID)
		}
	}
	if err := hs.SetConnectionProfileHolder(ctx, profileID, rt.ownKeyID()); err != nil {
		rt.logger.Warn("api: claim: set holder failed", "profile_id", profileID)
	}
	rt.auditHandoff(ctx, act, path, auditActionNodeClaimDone, map[string]string{"profile_id": profileID, "node_id": nodeID, "adopted": "true"})
}

// knownNodeName returns the name of the node this instance already links to the profile's machine, or empty.
func (rt *Router) knownNodeName(ctx context.Context, p store.ConnectionProfile) string {
	lister, ok := rt.apps.(interface {
		ListNodeProviderLinks(ctx context.Context, accountID string) ([]store.NodeProviderLink, error)
	})
	if !ok || rt.nodes == nil {
		return ""
	}
	links, err := lister.ListNodeProviderLinks(ctx, p.AccountID)
	if err != nil {
		return ""
	}
	for _, l := range links {
		if l.ProfileID == p.ID || l.MachineID == p.MachineID {
			if n, err := rt.nodes.GetNode(ctx, l.NodeID); err == nil {
				return n.Name
			}
		}
	}
	return ""
}
