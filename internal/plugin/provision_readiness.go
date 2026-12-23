package plugin

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

// ErrReadinessUnsupported means the plugin does not serve the readiness RPCs.
// It is a normal answer for a contract 1 plugin, never a failure.
var ErrReadinessUnsupported = errors.New("plugin: account readiness is not supported")

// ErrPrepareNotDeclared means the manifest does not declare readiness.prepare_account,
// so the host never calls PrepareAccount on it.
var ErrPrepareNotDeclared = errors.New("plugin: the manifest does not declare prepare_account")

// Readiness states and fixes as the host and the API speak them.
const (
	ReadinessOK      = "ok"
	ReadinessMissing = "missing"
	ReadinessBlocked = "blocked"
	ReadinessUnknown = "unknown"
	FixNone          = "none"
	FixPrepare       = "prepare"
	FixManual        = "manual"
)

const (
	maxReadinessChecks = 12
	maxDescribeChecks  = 24
	maxReadinessLabel  = 80
	maxReadinessDetail = 200
	maxCreatedPerCheck = 12
)

var readinessIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// ReadinessCheck is one sanitised account check.
type ReadinessCheck struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	State     string `json:"state"`
	Detail    string `json:"detail"`
	Fix       string `json:"fix"`
	ManualURL string `json:"manual_url,omitempty"`
}

// PrepareResult is the outcome of one check after PrepareAccount.
type PrepareResult struct {
	CheckID    string   `json:"check_id"`
	State      string   `json:"state"`
	Detail     string   `json:"detail"`
	CreatedIDs []string `json:"created_ids"`
}

// readinessAPI is the optional half of the generated client. A plugin built on
// an older contract answers Unimplemented, so it is asserted, not required.
type readinessAPI interface {
	DescribeReadiness(ctx context.Context, in *pluginpb.DescribeReadinessRequest, opts ...grpc.CallOption) (*pluginpb.DescribeReadinessResponse, error)
	PrepareAccount(ctx context.Context, in *pluginpb.PrepareAccountRequest, opts ...grpc.CallOption) (*pluginpb.PrepareAccountResponse, error)
}

func readinessOf(c cloudAPI) (readinessAPI, bool) {
	// ref: f6bb7c47eba4
	r, ok := c.(readinessAPI)
	return r, ok
}

// manifestFor reads the stored manifest of this plugin.
func (p *CloudProvisioner) manifestFor(ctx context.Context) (Manifest, error) {
	rec, err := p.m.store.GetPlugin(ctx, p.id)
	if err != nil {
		return Manifest{}, err
	}
	return ParseManifest([]byte(rec.Manifest))
}

// DescribeReadiness lists the account checks. A plugin without the RPC gives ErrReadinessUnsupported.
func (p *CloudProvisioner) DescribeReadiness(ctx context.Context, region string) ([]ReadinessCheck, error) {
	if !cloudIDPattern.MatchString(region) {
		return nil, errors.New("plugin: invalid region")
	}
	man, err := p.manifestFor(ctx)
	if err != nil {
		return nil, err
	}
	hosts, herr := man.linkHosts()
	if herr != nil {
		hosts = nil
	}
	var out []ReadinessCheck
	unsupported := false
	err = p.call(ctx, "describe_readiness", map[string]string{"region": region}, func(cctx context.Context, c cloudAPI, cred []byte, cc *cloudCall) error {
		ra, ok := readinessOf(c)
		if !ok {
			unsupported = true
			return nil
		}
		r, err := ra.DescribeReadiness(cctx, &pluginpb.DescribeReadinessRequest{Credential: cred, Region: region})
		if status.Code(err) == codes.Unimplemented {
			unsupported = true
			return nil
		}
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, x := range r.GetChecks() {
			if len(out) == maxDescribeChecks {
				break
			}
			if !readinessIDPattern.MatchString(x.GetId()) || cc.red.leaks(x.GetId()) || seen[x.GetId()] {
				return errors.New("plugin returned a readiness check with an invalid id")
			}
			seen[x.GetId()] = true
			url := x.GetManualUrl()
			if cc.red.leaks(url) || checkHTTPSLink("manual_url", url, hosts) != nil {
				url = ""
			}
			out = append(out, ReadinessCheck{
				ID: x.GetId(), Label: cc.red.cleanN(x.GetLabel(), maxReadinessLabel), State: readinessState(x.GetState()),
				Detail: cc.red.cleanN(x.GetDetail(), maxReadinessDetail), Fix: readinessFix(x.GetFix()), ManualURL: url,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if unsupported {
		return nil, ErrReadinessUnsupported
	}
	return out, nil
}

// PrepareAccount asks the plugin to create the missing free resources for checkIDs.
// The manifest must declare prepare_account, checked before any credential is read.
func (p *CloudProvisioner) PrepareAccount(ctx context.Context, region string, checkIDs []string) ([]PrepareResult, error) {
	if !cloudIDPattern.MatchString(region) {
		return nil, errors.New("plugin: invalid region")
	}
	if len(checkIDs) == 0 || len(checkIDs) > maxReadinessChecks {
		return nil, errors.New("plugin: prepare needs 1 to 12 check ids")
	}
	for i, id := range checkIDs {
		if !readinessIDPattern.MatchString(id) || slices.Index(checkIDs, id) != i {
			return nil, errors.New("plugin: invalid or repeated check id")
		}
	}
	man, err := p.manifestFor(ctx)
	if err != nil {
		return nil, err
	}
	if !man.Readiness.PrepareAccount {
		return nil, ErrPrepareNotDeclared
	}
	var out []PrepareResult
	unsupported := false
	audit := map[string]string{"region": region, "check_ids": strings.Join(checkIDs, ",")}
	err = p.call(ctx, "prepare_account", audit, func(cctx context.Context, c cloudAPI, cred []byte, cc *cloudCall) error {
		ra, ok := readinessOf(c)
		if !ok {
			unsupported = true
			return nil
		}
		r, err := ra.PrepareAccount(cctx, &pluginpb.PrepareAccountRequest{Credential: cred, Region: region, CheckIds: checkIDs})
		if status.Code(err) == codes.Unimplemented {
			unsupported = true
			return nil
		}
		if err != nil {
			return err
		}
		for _, x := range r.GetResults() {
			if len(out) == maxReadinessChecks {
				break
			}
			if !slices.Contains(checkIDs, x.GetCheckId()) {
				return errors.New("plugin returned a result for a check that was not asked for")
			}
			res := PrepareResult{CheckID: x.GetCheckId(), State: readinessState(x.GetState()), Detail: cc.red.cleanN(x.GetDetail(), maxReadinessDetail), CreatedIDs: []string{}}
			for _, id := range x.GetCreatedIds() {
				if len(res.CreatedIDs) == maxCreatedPerCheck {
					break
				}
				if !cloudIDPattern.MatchString(id) || cc.red.leaks(id) {
					return errors.New("plugin returned a created resource with an invalid id")
				}
				res.CreatedIDs = append(res.CreatedIDs, id)
			}
			out = append(out, res)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if unsupported {
		return nil, ErrReadinessUnsupported
	}
	return out, nil
}

func readinessState(s pluginpb.ReadinessState) string {
	switch s {
	case pluginpb.ReadinessState_READINESS_STATE_OK:
		return ReadinessOK
	case pluginpb.ReadinessState_READINESS_STATE_MISSING:
		return ReadinessMissing
	case pluginpb.ReadinessState_READINESS_STATE_BLOCKED:
		return ReadinessBlocked
	}
	return ReadinessUnknown
}

func readinessFix(f pluginpb.ReadinessFix) string {
	switch f {
	case pluginpb.ReadinessFix_READINESS_FIX_PREPARE:
		return FixPrepare
	case pluginpb.ReadinessFix_READINESS_FIX_MANUAL:
		return FixManual
	}
	return FixNone
}
