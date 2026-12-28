package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	auditActionTLSRotateApply = "tls.rotate.apply"
	auditActionTLSRotateItem  = "tls.rotate.item"

	errCodeTLSRotateEmpty   = "tls_rotate_empty_selection"
	errCodeTLSRotateTooMany = "tls_rotate_too_many"
	errCodeTLSRotateBusy    = "tls_rotate_busy"
	errCodeTLSRotateUnknown = "tls_rotate_unknown_host"

	// A job carries replacement files for a few certificates, never a bulk upload.
	maxTLSRotateBody = 2 << 20

	tlsRotateKindLibrary      = "library"
	tlsRotateKindDomainCustom = "domain_custom"
	tlsRotateKindACME         = "acme_host"

	tlsRotateActionRequest   = "company_ca_request"
	tlsRotateActionUpload    = "replace_upload"
	tlsRotateActionACME      = "reissue_acme"
	tlsRotateActionPendingUp = "upload_needed"

	tlsRotateStatusPlanned    = "planned"
	tlsRotateStatusRunning    = "running"
	tlsRotateStatusDone       = "done"
	tlsRotateStatusPending    = "pending"
	tlsRotateStatusFailed     = "failed"
	tlsRotateStatusRolledBack = "rolled_back"
	tlsRotateStatusSkipped    = "skipped"

	tlsRotateJobRunning     = "running"
	tlsRotateJobDone        = "done"
	tlsRotateJobNeedsAction = "needs_action"
	tlsRotateJobFailed      = "failed"

	tlsRotateRiskLow    = "low"
	tlsRotateRiskMedium = "medium"
)

// tlsRotateSelection says which certificates to replace. Several fields add up.
type tlsRotateSelection struct {
	Library []string `json:"library"`
	Domains []string `json:"domains"`
	// Issuer matches an issuer name (substring) or the SHA-256 of a CA certificate in the chain.
	Issuer string `json:"issuer"`
	// KeyFingerprint is the SHA-256 of the certificate's public key, never the private key.
	KeyFingerprint string `json:"key_fingerprint"`
	All            bool   `json:"all"`
}

type tlsRotatePlanRequest struct {
	tlsRotateSelection
	// Uploads lists library certificate ids that will be replaced from an uploaded file.
	Uploads []string `json:"uploads"`
}

// tlsRotateReplacement is input only: it is never stored, echoed or audited.
type tlsRotateReplacement struct {
	Cert  string `json:"cert"`
	Chain string `json:"chain"`
	Key   string `json:"key"`
}

type tlsRotateApplyRequest struct {
	tlsRotateSelection
	Replacements     map[string]tlsRotateReplacement `json:"replacements"`
	ContinueOnError  bool                            `json:"continue_on_error"`
	ConfirmLostHosts bool                            `json:"confirm_lost_hosts"`
	SwapCheck        *bool                           `json:"swap_check"`
}

// tlsRotateItem is one certificate in a plan or a job. It never holds key material.
type tlsRotateItem struct {
	Kind           string              `json:"kind"`
	ID             string              `json:"id"`
	Name           string              `json:"name"`
	Action         string              `json:"action"`
	Hosts          []string            `json:"hosts"`
	Risk           string              `json:"risk"`
	Issuer         string              `json:"issuer,omitempty"`
	KeyFingerprint string              `json:"key_fingerprint,omitempty"`
	Status         string              `json:"status"`
	Detail         string              `json:"detail,omitempty"`
	Task           string              `json:"task,omitempty"`
	RequestID      string              `json:"request_id,omitempty"`
	RolledBack     bool                `json:"rolled_back,omitempty"`
	SwapCheck      []tlsSwapHostResult `json:"swap_check,omitempty"`
}

type tlsRotatePlanSummary struct {
	Total       int            `json:"total"`
	ByAction    map[string]int `json:"by_action"`
	HostsAtRisk []string       `json:"hosts_at_risk"`
	Pending     int            `json:"pending_tasks"`
}

type tlsRotatePlanResponse struct {
	Items   []tlsRotateItem      `json:"items"`
	Summary tlsRotatePlanSummary `json:"summary"`
}

type tlsRotateJob struct {
	mu              sync.Mutex
	id              string
	status          string
	createdAt       time.Time
	finishedAt      time.Time
	continueOnError bool
	items           []tlsRotateItem
}

type tlsRotateJobResource struct {
	ID              string          `json:"id"`
	Status          string          `json:"status"`
	CreatedAt       string          `json:"created_at"`
	FinishedAt      string          `json:"finished_at,omitempty"`
	ContinueOnError bool            `json:"continue_on_error"`
	Items           []tlsRotateItem `json:"items"`
}

func (j *tlsRotateJob) resource() tlsRotateJobResource {
	// ref: b23dc75df9b7
	j.mu.Lock()
	defer j.mu.Unlock()
	out := tlsRotateJobResource{ID: j.id, Status: j.status, CreatedAt: j.createdAt.UTC().Format(time.RFC3339),
		ContinueOnError: j.continueOnError, Items: slices.Clone(j.items)}
	if !j.finishedAt.IsZero() {
		out.FinishedAt = j.finishedAt.UTC().Format(time.RFC3339)
	}
	return out
}

func (j *tlsRotateJob) update(i int, f func(*tlsRotateItem)) {
	j.mu.Lock()
	defer j.mu.Unlock()
	f(&j.items[i])
}

// Jobs live in memory: they are short and a restart simply ends the view of a finished one.
var tlsRotateJobs = struct {
	sync.Mutex
	byID    map[string]*tlsRotateJob
	order   []string
	running bool
}{byID: map[string]*tlsRotateJob{}}

func (rt *Router) registerTLSRotateRoutes(mux *http.ServeMux) {
	// Previews a certificate rotation.
	mux.HandleFunc("POST /api/v1/tls/rotate/plan", rt.requireAbility(AbilityRoot, rt.handleTLSRotatePlan))
	// Starts a certificate rotation from a reviewed plan.
	mux.HandleFunc("POST /api/v1/tls/rotate/apply", rt.requireAbility(AbilityRoot, rt.handleTLSRotateApply))
	// Progress of a certificate rotation job.
	mux.HandleFunc("GET /api/v1/tls/rotate/{job}", rt.requireAbility(AbilityRoot, rt.handleTLSRotateStatus))
}

// tlsRotateFacts are the public facts of a stored certificate chain used to match a selection.
type tlsRotateFacts struct {
	issuer string
	keyFP  string
	caFPs  []string
}

func tlsRotateChainFacts(chainPEM, issuer string) tlsRotateFacts {
	f := tlsRotateFacts{issuer: issuer}
	rest := []byte(chainPEM)
	for i := 0; ; i++ {
		var block *pem.Block
		if block, rest = pem.Decode(rest); block == nil {
			return f
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			continue
		}
		if i == 0 {
			sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
			f.keyFP = hex.EncodeToString(sum[:])
			if f.issuer == "" {
				f.issuer = cert.Issuer.String()
			}
			continue
		}
		sum := sha256.Sum256(cert.Raw)
		f.caFPs = append(f.caFPs, hex.EncodeToString(sum[:]))
	}
}

func (rt *Router) tlsRotateSecretChain(ctx context.Context, ref string) string {
	if r, ok := rt.domainTLSCertSecrets.(tlsLibraryKeyReader); ok && ref != "" {
		if chain, err := r.Resolve(ctx, ref, store.DomainTLSCertCertificateEnvKey); err == nil {
			return chain
		}
	}
	return ""
}

func (sel tlsRotateSelection) matchesFacts(f tlsRotateFacts) bool {
	if sel.Issuer != "" && (strings.Contains(strings.ToLower(f.issuer), sel.Issuer) || slices.Contains(f.caFPs, sel.Issuer)) {
		return true
	}
	return sel.KeyFingerprint != "" && f.keyFP == sel.KeyFingerprint
}

func (sel tlsRotateSelection) empty() bool {
	return !sel.All && len(sel.Library) == 0 && len(sel.Domains) == 0 && sel.Issuer == "" && sel.KeyFingerprint == ""
}

func (sel tlsRotateSelection) normalized() tlsRotateSelection {
	sel.Issuer = strings.ToLower(strings.TrimSpace(sel.Issuer))
	sel.KeyFingerprint = strings.ToLower(strings.TrimSpace(sel.KeyFingerprint))
	return sel
}

// tlsRotatePlan resolves a selection into one item per certificate, without changing anything.
func (rt *Router) tlsRotatePlan(ctx context.Context, s tlsLibraryStore, sel tlsRotateSelection, uploads map[string]bool) ([]tlsRotateItem, error) {
	sel = sel.normalized()
	libs := map[string]bool{}
	for _, id := range sel.Library {
		libs[strings.TrimSpace(id)] = true
	}
	domains := map[string]bool{}
	for _, d := range sel.Domains {
		if d = tlsLibraryHostName(d); d != "" {
			domains[d] = true
		}
	}
	certs, err := s.ListTLSLibraryCerts(ctx)
	if err != nil {
		return nil, err
	}
	rows, _, err := rt.tlsLibraryCoverage(ctx, s)
	if err != nil {
		return nil, err
	}
	served := map[string][]string{}
	hostCert := map[string]string{}
	for _, row := range rows {
		if row.Source == tlsSourceLibrary {
			served[row.CertID] = append(served[row.CertID], row.Host)
			hostCert[row.Host] = row.CertID
		}
	}
	items := []tlsRotateItem{}
	matched := map[string]bool{}
	for _, c := range certs {
		f := tlsRotateChainFacts(rt.tlsRotateSecretChain(ctx, c.Active.SecretRef), c.Active.Issuer)
		picked := sel.All || libs[c.ID] || sel.matchesFacts(f)
		for d := range domains {
			if hostCert[d] == c.ID {
				picked, matched[d] = true, true
			}
		}
		if !picked {
			continue
		}
		it := tlsRotateItem{Kind: tlsRotateKindLibrary, ID: c.ID, Name: c.Name, Action: tlsRotateActionRequest,
			Hosts: slices.Clone(served[c.ID]), Risk: tlsRotateRiskLow, Issuer: c.Active.Issuer, KeyFingerprint: f.keyFP,
			Status: tlsRotateStatusPlanned, Task: "complete_request"}
		if uploads[c.ID] {
			it.Action, it.Task = tlsRotateActionUpload, ""
			if len(it.Hosts) > 0 {
				it.Risk = tlsRotateRiskMedium
			}
		}
		if it.Hosts == nil {
			it.Hosts = []string{}
		}
		items = append(items, it)
	}
	custom, err := rt.domainTLSCert.ListDomainTLSCerts(ctx)
	if err != nil {
		return nil, err
	}
	for _, u := range custom {
		host := tlsLibraryHostName(u.Domain)
		f := tlsRotateChainFacts(rt.tlsRotateSecretChain(ctx, store.DomainTLSCertSecretsKey(u.Domain)), "")
		if !sel.All && !domains[host] && !sel.matchesFacts(f) {
			continue
		}
		matched[host] = true
		items = append(items, tlsRotateItem{Kind: tlsRotateKindDomainCustom, ID: host, Name: host, Action: tlsRotateActionPendingUp,
			Hosts: []string{host}, Risk: tlsRotateRiskLow, Issuer: f.issuer, KeyFingerprint: f.keyFP,
			Status: tlsRotateStatusPlanned, Task: "upload_certificate"})
	}
	for _, row := range rows {
		if row.Source != tlsSourceAutomatic || (!sel.All && !domains[row.Host]) {
			continue
		}
		matched[row.Host] = true
		items = append(items, tlsRotateItem{Kind: tlsRotateKindACME, ID: row.Host, Name: row.Host, Action: tlsRotateActionACME,
			Hosts: []string{row.Host}, Risk: tlsRotateRiskMedium, Status: tlsRotateStatusPlanned})
	}
	return items, rt.tlsRotateUnknown(domains, matched)
}

type tlsRotateUnknownError struct{ hosts []string }

func (e tlsRotateUnknownError) Error() string {
	return "these hosts are not served here: " + strings.Join(e.hosts, ", ")
}

func (rt *Router) tlsRotateUnknown(domains, matched map[string]bool) error {
	var missing []string
	for d := range domains {
		if !matched[d] {
			missing = append(missing, d)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	sort.Strings(missing)
	return tlsRotateUnknownError{hosts: missing}
}

func (rt *Router) tlsRotateBuildPlan(w http.ResponseWriter, r *http.Request, sel tlsRotateSelection, uploads map[string]bool) ([]tlsRotateItem, bool) {
	s, ok := rt.tlsLibrary(w)
	if !ok {
		return nil, false
	}
	if sel.empty() {
		writeCodedError(w, http.StatusBadRequest, errCodeTLSRotateEmpty, "pick certificates, hosts, an issuer, a key fingerprint or all")
		return nil, false
	}
	items, err := rt.tlsRotatePlan(r.Context(), s, sel, uploads)
	var unknown tlsRotateUnknownError
	switch {
	case err == nil:
	case asTLSRotateUnknown(err, &unknown):
		writeCodedError(w, http.StatusBadRequest, errCodeTLSRotateUnknown, err.Error())
		return nil, false
	default:
		rt.internalError(w, "api: tls rotate plan failed", err)
		return nil, false
	}
	if len(items) == 0 {
		writeCodedError(w, http.StatusBadRequest, errCodeTLSRotateEmpty, "the selection matches no certificate")
		return nil, false
	}
	var hosts []string
	for _, it := range items {
		hosts = append(hosts, it.Hosts...)
	}
	if !rt.guardTLSHosts(w, r, hosts, nil) {
		return nil, false
	}
	if limit := max(rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyTLSRotateMaxItems), 1); len(items) > limit {
		writeCodedError(w, http.StatusBadRequest, errCodeTLSRotateTooMany,
			"the selection holds "+strconv.Itoa(len(items))+" certificates, over the limit of "+strconv.Itoa(limit)+" per job")
		return nil, false
	}
	return items, true
}

func asTLSRotateUnknown(err error, out *tlsRotateUnknownError) bool {
	return errors.As(err, out)
}

func tlsRotateSummary(items []tlsRotateItem) tlsRotatePlanSummary {
	sum := tlsRotatePlanSummary{Total: len(items), ByAction: map[string]int{}, HostsAtRisk: []string{}}
	seen := map[string]bool{}
	for _, it := range items {
		sum.ByAction[it.Action]++
		if it.Task != "" {
			sum.Pending++
		}
		if it.Action == tlsRotateActionUpload || it.Action == tlsRotateActionACME {
			for _, h := range it.Hosts {
				if !seen[h] {
					seen[h] = true
					sum.HostsAtRisk = append(sum.HostsAtRisk, h)
				}
			}
		}
	}
	sort.Strings(sum.HostsAtRisk)
	return sum
}

func (rt *Router) handleTLSRotatePlan(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[tlsRotatePlanRequest](w, r, maxTLSRotateBody)
	if !ok {
		return
	}
	uploads := map[string]bool{}
	for _, id := range req.Uploads {
		uploads[strings.TrimSpace(id)] = true
	}
	items, ok := rt.tlsRotateBuildPlan(w, r, req.tlsRotateSelection, uploads)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, tlsRotatePlanResponse{Items: items, Summary: tlsRotateSummary(items)})
}

func (rt *Router) handleTLSRotateApply(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[tlsRotateApplyRequest](w, r, maxTLSRotateBody)
	if !ok {
		return
	}
	uploads := map[string]bool{}
	for id := range req.Replacements {
		uploads[id] = true
	}
	items, ok := rt.tlsRotateBuildPlan(w, r, req.tlsRotateSelection, uploads)
	if !ok {
		return
	}
	id, err := newTLSLibraryID()
	if err != nil {
		rt.internalError(w, "api: tls rotate job id failed", err)
		return
	}
	job := &tlsRotateJob{id: id, status: tlsRotateJobRunning, createdAt: time.Now(), continueOnError: req.ContinueOnError, items: items}
	tlsRotateJobs.Lock()
	if tlsRotateJobs.running {
		tlsRotateJobs.Unlock()
		writeCodedError(w, http.StatusConflict, errCodeTLSRotateBusy, "another rotation job is still running")
		return
	}
	tlsRotateJobs.running = true
	tlsRotateJobs.byID[id] = job
	tlsRotateJobs.order = append(tlsRotateJobs.order, id)
	tlsRotateJobs.Unlock()

	rt.auditTLSRotate(r, auditActionTLSRotateApply, http.StatusAccepted, map[string]string{"job": id, "items": strconv.Itoa(len(items))})
	// The job outlives the request, keeping the caller's identity for each audit entry.
	base := r.Clone(context.WithoutCancel(r.Context()))
	go rt.runTLSRotateJob(base, job, req)
	writeJSON(w, http.StatusAccepted, job.resource())
}

func (rt *Router) handleTLSRotateStatus(w http.ResponseWriter, r *http.Request) {
	tlsRotateJobs.Lock()
	job, ok := tlsRotateJobs.byID[r.PathValue("job")]
	tlsRotateJobs.Unlock()
	if !ok {
		writeError(w, http.StatusNotFound, "rotation job not found")
		return
	}
	writeJSON(w, http.StatusOK, job.resource())
}

// tlsRotateRecorder collects what an existing handler wrote, so a job reuses the exact
// single-certificate paths (validation, safe swap, audit) instead of copying them.
type tlsRotateRecorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *tlsRotateRecorder) Header() http.Header { return w.header }
func (w *tlsRotateRecorder) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(b)
}
func (w *tlsRotateRecorder) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
}

type tlsRotateReply struct {
	Error       string              `json:"error"`
	Code        string              `json:"code"`
	ID          string              `json:"id"`
	RolledBack  bool                `json:"rolled_back"`
	SwapCheck   []tlsSwapHostResult `json:"swap_check"`
	SwapWarning string              `json:"swap_warning"`
}

func tlsRotateCall(ctx context.Context, base *http.Request, h func(http.ResponseWriter, *http.Request), method, path, id string, body any) (int, tlsRotateReply) {
	var buf []byte
	if body != nil {
		buf, _ = json.Marshal(body)
	}
	req := base.Clone(ctx)
	req.Method, req.URL = method, &url.URL{Path: path}
	req.Body, req.ContentLength = io.NopCloser(bytes.NewReader(buf)), int64(len(buf))
	if id != "" {
		req.SetPathValue("id", id)
	}
	rec := &tlsRotateRecorder{header: http.Header{}}
	h(rec, req)
	var reply tlsRotateReply
	_ = json.Unmarshal(rec.body.Bytes(), &reply)
	return rec.status, reply
}

// runTLSRotateJob walks the items in order. A failed item is rolled back by its own
// path, and the job stops there unless the caller asked to continue.
func (rt *Router) runTLSRotateJob(base *http.Request, job *tlsRotateJob, req tlsRotateApplyRequest) {
	defer func() {
		tlsRotateJobs.Lock()
		tlsRotateJobs.running = false
		tlsRotateJobs.Unlock()
	}()
	ctx := base.Context()
	perItem := time.Duration(max(rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSRotateItemTimeout), 5)) * time.Second
	failed, stopped := false, false
	for i := range job.items {
		if stopped {
			job.update(i, func(it *tlsRotateItem) {
				it.Status, it.Detail = tlsRotateStatusSkipped, "not run because an earlier certificate failed"
			})
			continue
		}
		job.update(i, func(it *tlsRotateItem) { it.Status = tlsRotateStatusRunning })
		itemCtx, cancel := context.WithTimeout(ctx, perItem)
		item := job.items[i]
		rt.runTLSRotateItem(itemCtx, base, job, i, item, req)
		cancel()
		job.mu.Lock()
		res := job.items[i]
		job.mu.Unlock()
		rt.auditTLSRotate(base, auditActionTLSRotateItem, tlsRotateItemStatusCode(res.Status), map[string]string{
			"job": job.id, "kind": res.Kind, "id": res.ID, "action": res.Action, "status": res.Status, "detail": res.Detail})
		if res.Status == tlsRotateStatusFailed || res.Status == tlsRotateStatusRolledBack {
			failed = true
			stopped = !req.ContinueOnError
		}
	}
	pending := false
	for _, it := range job.resource().Items {
		pending = pending || it.Status == tlsRotateStatusPending
	}
	job.mu.Lock()
	job.finishedAt = time.Now()
	switch {
	case failed:
		job.status = tlsRotateJobFailed
	case pending:
		job.status = tlsRotateJobNeedsAction
	default:
		job.status = tlsRotateJobDone
	}
	job.mu.Unlock()
	rt.trimTLSRotateJobs(ctx)
}

func tlsRotateItemStatusCode(status string) int {
	switch status {
	case tlsRotateStatusDone:
		return http.StatusOK
	case tlsRotateStatusPending:
		return http.StatusAccepted
	case tlsRotateStatusRolledBack:
		return http.StatusBadGateway
	case tlsRotateStatusSkipped:
		return http.StatusNoContent
	}
	return http.StatusInternalServerError
}

func (rt *Router) trimTLSRotateJobs(ctx context.Context) {
	keep := max(rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSRotateJobsKept), 1)
	tlsRotateJobs.Lock()
	defer tlsRotateJobs.Unlock()
	for len(tlsRotateJobs.order) > keep {
		delete(tlsRotateJobs.byID, tlsRotateJobs.order[0])
		tlsRotateJobs.order = tlsRotateJobs.order[1:]
	}
}

func (rt *Router) runTLSRotateItem(ctx context.Context, base *http.Request, job *tlsRotateJob, i int, item tlsRotateItem, req tlsRotateApplyRequest) {
	set := func(status, detail string, f func(*tlsRotateItem)) {
		job.update(i, func(it *tlsRotateItem) {
			it.Status, it.Detail = status, detail
			if f != nil {
				f(it)
			}
		})
	}
	switch item.Action {
	case tlsRotateActionPendingUp:
		set(tlsRotateStatusPending, "upload a new certificate for this host in its domain settings", nil)
	case tlsRotateActionACME:
		code, reply := tlsRotateCall(ctx, base, func(w http.ResponseWriter, r *http.Request) { rt.renewCertificateFor(w, r, item.ID) },
			http.MethodPost, "/api/v1/tls/rotate/renew", "", nil)
		if code == http.StatusAccepted {
			set(tlsRotateStatusDone, "a new automatic certificate was requested", nil)
			return
		}
		set(tlsRotateStatusFailed, tlsRotateFailure(code, reply), nil)
	case tlsRotateActionRequest:
		c, found, err := rt.tlsRotateLibraryCert(ctx, item.ID)
		if err != nil || !found {
			set(tlsRotateStatusFailed, "the certificate could not be read", nil)
			return
		}
		body := tlsLibraryRequestCreate{Name: c.Name, SANs: c.Active.SANs}
		code, reply := tlsRotateCall(ctx, base, rt.handleCreateTLSLibraryRequest, http.MethodPost, "/api/v1/tls/library-requests", "", body)
		if code == http.StatusCreated {
			set(tlsRotateStatusPending, "send the new signing request to your CA, then complete it", func(it *tlsRotateItem) { it.RequestID = reply.ID })
			return
		}
		set(tlsRotateStatusFailed, tlsRotateFailure(code, reply), nil)
	case tlsRotateActionUpload:
		rep := req.Replacements[item.ID]
		body := tlsLibraryUploadRequest{Cert: rep.Cert, Chain: rep.Chain, Key: rep.Key, ConfirmLostHosts: req.ConfirmLostHosts, SwapCheck: req.SwapCheck}
		code, reply := tlsRotateCall(ctx, base, rt.handleReplaceTLSLibraryCert, http.MethodPut, "/api/v1/tls/library/"+item.ID, item.ID, body)
		switch {
		case code == http.StatusOK:
			set(tlsRotateStatusDone, reply.SwapWarning, func(it *tlsRotateItem) { it.SwapCheck = reply.SwapCheck })
		case reply.Code == errCodeTLSLibrarySwapFailed:
			set(tlsRotateStatusRolledBack, reply.Error, func(it *tlsRotateItem) { it.RolledBack, it.SwapCheck = reply.RolledBack, reply.SwapCheck })
		default:
			set(tlsRotateStatusFailed, tlsRotateFailure(code, reply), nil)
		}
	}
}

func tlsRotateFailure(code int, reply tlsRotateReply) string {
	if reply.Error != "" {
		return reply.Error
	}
	return "the step failed with status " + strconv.Itoa(code)
}

func (rt *Router) tlsRotateLibraryCert(ctx context.Context, id string) (store.TLSLibraryCert, bool, error) {
	s, ok := rt.domainTLSCert.(tlsLibraryStore)
	if !ok {
		return store.TLSLibraryCert{}, false, nil
	}
	return s.GetTLSLibraryCert(ctx, id)
}

// auditTLSRotate records ids, names and statuses only, never key material.
func (rt *Router) auditTLSRotate(r *http.Request, action string, status int, detail map[string]string) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: tls rotate audit id failed", slog.String("error", err.Error()))
		return
	}
	actorType, actorID, actorName, _ := rt.currentActor(r)
	raw, _ := json.Marshal(detail)
	entry := store.AuditEntry{
		ID: id, ActorType: actorType, ActorID: actorID, ActorName: actorName, Ability: AbilityRoot,
		Method: r.Method, Path: "/api/v1/tls/rotate", StatusCode: status, RemoteAddr: clientIP(r),
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: action, Detail: string(raw),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: save tls rotate audit entry failed", slog.String("error", err.Error()))
	}
}
