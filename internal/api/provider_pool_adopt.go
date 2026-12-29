package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/providerpool"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/sshprovision"
	"github.com/glincker/levelrail/internal/store"
)

// Audit actions of the adoption steps; details never hold a key, token or fingerprint secret.
const auditActionAdoptPrefix = "provider_pool.adopt."

const (
	adoptKeyService = "node-provider/provider-pool-adoption"
	adoptKeyEnv     = "ssh_key"
)

// adoptEnrollPoll is how often an adoption looks at the provisioning row while the node enrolls.
var adoptEnrollPoll = 2 * time.Second

var adoptSSHUserRe = lazyre.New(`^[a-z_][a-z0-9_-]{0,31}$`)

// providerLinkWriter is the write side of the link table; a store without it cannot adopt.
type providerLinkWriter interface {
	SaveNodeProviderLink(ctx context.Context, l store.NodeProviderLink) error
}

type providerAdoption struct {
	ad *providerpool.Adopter
	q  *providerpool.Queue
}

var providerAdoptions sync.Map

// adoptKeyStore keeps the private adoption key in the sealed secret store.
type adoptKeyStore struct{ s NodeProviderSecrets }

func (k adoptKeyStore) LoadKey(ctx context.Context) (string, bool, error) {
	// ref: ceb2e86dabd0
	ok, err := k.s.Exists(ctx, adoptKeyService, adoptKeyEnv)
	if err != nil || !ok {
		return "", false, err
	}
	v, err := k.s.Resolve(ctx, adoptKeyService, adoptKeyEnv)
	return v, err == nil, err
}

func (k adoptKeyStore) SaveKey(ctx context.Context, pemText string) error {
	return k.s.SetValue(ctx, adoptKeyService, adoptKeyEnv, pemText)
}

// providerAdoption returns the per-router adopter and queue, or nil when the pieces are missing.
func (rt *Router) providerAdoption() *providerAdoption {
	if v, ok := providerAdoptions.Load(rt); ok {
		return v.(*providerAdoption)
	}
	inv := rt.providerPool()
	lw, ok := rt.apps.(providerLinkWriter)
	if inv == nil || !ok || rt.nodeProviderSecrets == nil || rt.sshProvisions == nil {
		return nil
	}
	ad := &providerpool.Adopter{
		Inv:       inv,
		Keys:      providerpool.NewKeyring(adoptKeyStore{s: rt.nodeProviderSecrets}, rt.brand.ShortName+"-adopt"),
		Scan:      rt.adoptScan,
		Provision: rt.adoptProvision,
		SaveLink: func(ctx context.Context, l providerpool.AdoptLink) error {
			return lw.SaveNodeProviderLink(ctx, store.NodeProviderLink{NodeID: l.NodeID, AccountID: l.AccountID, Provider: l.Provider, MachineID: l.MachineID, LastState: l.State})
		},
		Audit: rt.auditAdoptStep,
		RemoveKey: func(ctx context.Context) bool {
			return rt.runtimeSettings == nil || rt.runtimeSettings.Bool(ctx, runtimesettings.KeyProviderPoolRemoveKeyAfterAdopt)
		},
		ScanTimeout: func(context.Context) time.Duration { return sshPreflightTimeout },
	}
	q := providerpool.NewQueue(ad, func(ctx context.Context) int {
		if rt.runtimeSettings == nil {
			return 0
		}
		return rt.runtimeSettings.Int(ctx, runtimesettings.KeyProviderPoolAdoptionHistory)
	})
	v, _ := providerAdoptions.LoadOrStore(rt, &providerAdoption{ad: ad, q: q})
	return v.(*providerAdoption)
}

func (rt *Router) adoptScan(ctx context.Context, host string, port int) ([]providerpool.HostKey, error) {
	keys, err := rt.sshProvisionerOrDefault().ScanHostKeys(ctx, host, port)
	if err != nil {
		return nil, err
	}
	out := make([]providerpool.HostKey, 0, len(keys))
	for _, k := range keys {
		out = append(out, providerpool.HostKey{Type: k.Type, Fingerprint: k.Fingerprint})
	}
	return out, nil
}

// adoptProvision runs the existing SSH install with the adoption key and waits until the node enrolled.
// The key goes straight into the in-process credentials, never into a row, log or response.
func (rt *Router) adoptProvision(ctx context.Context, job providerpool.ProvisionJob) (providerpool.ProvisionOutcome, error) {
	fp, ok := sshprovision.NormalizeFingerprint(job.HostKey)
	if !ok {
		return providerpool.ProvisionOutcome{}, errors.New("the host key fingerprint is malformed")
	}
	role, msg := normalizeNodeRole(job.Role)
	if msg != "" {
		return providerpool.ProvisionOutcome{}, errors.New(msg)
	}
	rec, params, err := rt.prepareSSHProvision(ctx, job.Name, role, fp, job.ControlPlaneAddr)
	if errors.Is(err, errSSHNameTaken) {
		return providerpool.ProvisionOutcome{}, errors.New("a node or an in-progress provision already uses the name " + job.Name)
	}
	if err != nil {
		return providerpool.ProvisionOutcome{}, err
	}
	if job.Progress != nil {
		job.Progress(rec.ID)
	}
	out := providerpool.ProvisionOutcome{ProvisionID: rec.ID}
	creds := sshprovision.Credentials{
		Host: job.Host, Port: job.Port, Username: job.Username, Auth: sshprovision.AuthKey,
		PrivateKey: job.PrivateKey, HostKeyFingerprint: fp,
	}
	// A cancel stops the install itself; once it has run, the wait and the link save outlive the job context.
	rt.runSSHNodeProvisionCtx(ctx, rec.ID, creds, params)
	ctx, cancelWait := context.WithTimeout(context.WithoutCancel(ctx), sshNodeProvisionTimeout())
	defer cancelWait()
	tick := time.NewTicker(adoptEnrollPoll)
	defer tick.Stop()
	for {
		p, err := rt.sshProvisions.GetSSHNodeProvision(ctx, rec.ID)
		if err != nil {
			return out, err
		}
		if p.Status != store.SSHNodeProvisionStatusFailed && p.Status != store.SSHNodeProvisionStatusReady {
			p = rt.refreshSSHNodeProvision(ctx, p)
		}
		switch p.Status {
		case store.SSHNodeProvisionStatusReady:
			out.NodeID = p.NodeID
			return out, nil
		case store.SSHNodeProvisionStatusFailed:
			return out, errors.New(ifEmptyStr(p.FailureReason, "the install failed"))
		}
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-tick.C:
		}
	}
}

func ifEmptyStr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func (rt *Router) auditAdoptStep(ctx context.Context, s providerpool.AuditStep) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	detail := map[string]string{"account": s.AccountID, "machine": s.MachineID}
	for k, v := range s.Detail {
		detail[k] = v
	}
	body, _ := json.Marshal(detail)
	entry := store.AuditEntry{
		ID: id, ActorType: s.Actor.Type, ActorID: s.Actor.ID, ActorName: s.Actor.Name, Ability: AbilityRoot, Method: auditMethodEvent,
		Path: "/api/v1/cloud-accounts/" + s.AccountID + "/machines/" + s.MachineID + "/adopt", StatusCode: http.StatusOK,
		CreatedAt: store.FormatAuditTime(time.Now()), Action: auditActionAdoptPrefix + s.Step, Detail: string(body),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(ctx), entry); err != nil {
		rt.logger.Warn("api: provider adoption audit save failed", "step", s.Step)
	}
}

// adoptCallerIsPerson is true for a signed-in session or a token owned by a user and not labeled as an agent.
func (rt *Router) adoptCallerIsPerson(r *http.Request) bool {
	if _, pinned := rt.currentPinnedSession(r); pinned {
		return false
	}
	if _, ok := rt.currentSessionUserID(r); ok {
		return true
	}
	raw, ok := bearerToken(r)
	if !ok {
		return false
	}
	rec, err := rt.lookupBearerToken(r.Context(), raw)
	return err == nil && rec.AgentName == "" && rec.OwnerUserID != ""
}

// adoptGate answers the shared checks: a person, and a store that can adopt.
func (rt *Router) adoptGate(w http.ResponseWriter, r *http.Request) (*providerAdoption, bool) {
	if !rt.adoptCallerIsPerson(r) {
		writeError(w, http.StatusForbidden, "adopting a machine needs a signed-in person or a token owned by one, agents cannot do it")
		return nil, false
	}
	pa := rt.providerAdoption()
	if pa == nil {
		writeError(w, http.StatusNotImplemented, "machine adoption is not available on this install")
		return nil, false
	}
	return pa, true
}

type adoptSSHKeyWire struct {
	PublicKey   string `json:"public_key"`
	Fingerprint string `json:"fingerprint"`
	Algorithm   string `json:"algorithm"`
}

// handleGetAdoptSSHKey returns the public half of this install's adoption key, minting the pair on first use.
func (rt *Router) handleGetAdoptSSHKey(w http.ResponseWriter, r *http.Request) {
	if !rt.adoptCallerIsPerson(r) {
		writeError(w, http.StatusForbidden, "this needs a signed-in person or a token owned by one, agents cannot do it")
		return
	}
	pa := rt.providerAdoption()
	if pa == nil {
		writeError(w, http.StatusNotImplemented, "machine adoption is not available on this install")
		return
	}
	line, err := pa.ad.Keys.PublicKey(r.Context())
	if err != nil {
		rt.internalError(w, "api: adoption key unavailable", err)
		return
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil {
		rt.internalError(w, "api: adoption key unreadable", err)
		return
	}
	writeJSON(w, http.StatusOK, adoptSSHKeyWire{PublicKey: line, Fingerprint: ssh.FingerprintSHA256(pub), Algorithm: pub.Type()})
}

type adoptOptions struct {
	Name             string `json:"name,omitempty"`
	Username         string `json:"username,omitempty"`
	Port             int    `json:"port,omitempty"`
	Role             string `json:"role,omitempty"`
	ControlPlaneAddr string `json:"control_plane_addr,omitempty"`
	// HostKey is the fingerprint the user confirmed; without it the run stops at pending_host_key.
	HostKey string `json:"host_key,omitempty"`
	// KeyInstalled confirms the user added the adoption key by hand where the provider cannot.
	KeyInstalled bool `json:"key_installed,omitempty"`
}

type adoptBulkRequest struct {
	adoptOptions
	MachineIDs []string `json:"machine_ids"`
	// HostKeys maps a machine id to the fingerprint confirmed for it.
	HostKeys map[string]string `json:"host_keys,omitempty"`
}

// adoptRequestFor validates the options and builds the pool request for one machine.
func (rt *Router) adoptRequestFor(w http.ResponseWriter, r *http.Request, a store.CloudAccount, machineID, hostKey string, o adoptOptions) (providerpool.AdoptRequest, bool) {
	bad := func(msg string) (providerpool.AdoptRequest, bool) {
		writeError(w, http.StatusBadRequest, msg)
		return providerpool.AdoptRequest{}, false
	}
	if o.Name != "" && !nodeProvisionNameRe.MatchString(o.Name) {
		return bad("name must start with a lowercase letter and contain only lowercase letters, digits and hyphens")
	}
	if o.Username != "" && !adoptSSHUserRe.MatchString(o.Username) {
		return bad("username is not a valid SSH user name")
	}
	if o.Port < 0 || o.Port > 65535 {
		return bad("port must be between 1 and 65535")
	}
	if _, msg := normalizeNodeRole(o.Role); msg != "" {
		return bad(msg)
	}
	addr := o.ControlPlaneAddr
	if addr == "" {
		addr = rt.defaultControlPlaneAddr()
	}
	if !controlPlaneAddrRe.MatchString(addr) {
		return bad("control_plane_addr must be host:port, or set the agent advertise host so it can be filled in")
	}
	if hostKey != "" {
		fp, ok := sshprovision.NormalizeFingerprint(hostKey)
		if !ok {
			return bad("host_key must be SHA256:... as the host key scan shows it")
		}
		hostKey = fp
	}
	act := rt.accessActor(r)
	return providerpool.AdoptRequest{
		AccountID: a.ID, Provider: a.Provider, MachineID: machineID, Actor: providerpool.Actor{Type: act.kind, ID: act.id, Name: act.name},
		Name: o.Name, Username: o.Username, Port: o.Port, Role: o.Role, ControlPlaneAddr: addr, HostKey: hostKey, KeyInstalled: o.KeyInstalled,
	}, true
}

// writeAdoptError maps a precheck error to an answer.
func (rt *Router) writeAdoptError(w http.ResponseWriter, err error, account string) {
	switch {
	case errors.Is(err, providerpool.ErrMachineNotFound):
		writeError(w, http.StatusNotFound, "the machine was not found at the provider")
	case errors.Is(err, providerpool.ErrNotRunning), errors.Is(err, providerpool.ErrAlreadyNode), errors.Is(err, providerpool.ErrAmbiguousNode):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, providerpool.ErrNoAddress):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, providerpool.ErrAdoptUnavailable):
		writeError(w, http.StatusNotImplemented, "machine adoption is not available on this install")
	case errors.Is(err, store.ErrCloudAccountNotFound):
		writeError(w, http.StatusNotFound, "cloud account not found")
	default:
		rt.writeInstanceError(w, err, account)
	}
}

// handleAdoptProviderMachine queues the adoption of one machine; the answer is the job to poll.
func (rt *Router) handleAdoptProviderMachine(w http.ResponseWriter, r *http.Request) {
	pa, ok := rt.adoptGate(w, r)
	if !ok {
		return
	}
	var o adoptOptions
	if !decodeReq(w, r, &o) {
		return
	}
	a, ok := rt.loadCloudAccount(w, r)
	if !ok {
		return
	}
	mid := r.PathValue("mid")
	m, err := pa.ad.Precheck(r.Context(), a.ID, mid)
	if err != nil {
		rt.writeAdoptError(w, err, a.ID)
		return
	}
	if !regionAllowed(a, m.Region) {
		writeError(w, http.StatusForbidden, "the account may not use the region of this machine")
		return
	}
	req, ok := rt.adoptRequestFor(w, r, a, mid, o.HostKey, o)
	if !ok {
		return
	}
	job, err := pa.q.Submit(r.Context(), a.ID, []providerpool.AdoptRequest{req})
	if err != nil {
		rt.internalError(w, "api: queue adoption failed", err)
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

// handleAdoptProviderMachines queues several machines of one account as a single job.
func (rt *Router) handleAdoptProviderMachines(w http.ResponseWriter, r *http.Request) {
	pa, ok := rt.adoptGate(w, r)
	if !ok {
		return
	}
	var body adoptBulkRequest
	if !decodeReq(w, r, &body) {
		return
	}
	if len(body.MachineIDs) == 0 {
		writeError(w, http.StatusBadRequest, "machine_ids must name at least one machine")
		return
	}
	if body.Name != "" {
		writeError(w, http.StatusBadRequest, "name applies to one machine, leave it out of a bulk adoption")
		return
	}
	a, ok := rt.loadCloudAccount(w, r)
	if !ok {
		return
	}
	var reqs []providerpool.AdoptRequest
	seen := map[string]bool{}
	for _, mid := range body.MachineIDs {
		if seen[mid] {
			continue
		}
		seen[mid] = true
		m, err := pa.ad.Inv.Get(r.Context(), a.ID, mid, false)
		if err != nil {
			rt.writeAdoptError(w, err, a.ID)
			return
		}
		if !regionAllowed(a, m.Region) {
			writeError(w, http.StatusForbidden, "the account may not use the region of machine "+mid)
			return
		}
		req, ok := rt.adoptRequestFor(w, r, a, mid, body.HostKeys[mid], body.adoptOptions)
		if !ok {
			return
		}
		reqs = append(reqs, req)
	}
	for k := range body.HostKeys {
		if !seen[k] {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("host_keys names machine %q that is not in machine_ids", k))
			return
		}
	}
	job, err := pa.q.Submit(r.Context(), a.ID, reqs)
	if err != nil {
		rt.internalError(w, "api: queue adoption failed", err)
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

// handleListAdoptions lists adoption jobs, newest first; ?account= narrows it.
func (rt *Router) handleListAdoptions(w http.ResponseWriter, r *http.Request) {
	if !rt.adoptCallerIsPerson(r) {
		writeError(w, http.StatusForbidden, "this needs a signed-in person or a token owned by one, agents cannot do it")
		return
	}
	pa := rt.providerAdoption()
	if pa == nil {
		writeJSON(w, http.StatusOK, []providerpool.Job{})
		return
	}
	writeJSON(w, http.StatusOK, pa.q.List(strings.TrimSpace(r.URL.Query().Get("account"))))
}

// handleGetAdoption returns one adoption job.
func (rt *Router) handleGetAdoption(w http.ResponseWriter, r *http.Request) {
	if !rt.adoptCallerIsPerson(r) {
		writeError(w, http.StatusForbidden, "this needs a signed-in person or a token owned by one, agents cannot do it")
		return
	}
	pa := rt.providerAdoption()
	if pa == nil {
		writeError(w, http.StatusNotFound, "adoption job not found")
		return
	}
	j, err := pa.q.Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "adoption job not found")
		return
	}
	writeJSON(w, http.StatusOK, j)
}

// handleCancelAdoption stops a job: waiting machines are skipped and the running one is aborted.
func (rt *Router) handleCancelAdoption(w http.ResponseWriter, r *http.Request) {
	pa, ok := rt.adoptGate(w, r)
	if !ok {
		return
	}
	j, err := pa.q.Cancel(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "adoption job not found")
		return
	}
	writeJSON(w, http.StatusOK, j)
}
