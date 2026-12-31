// Package cloudcontract is a test helper: one table of named checks that every
// cloud_provider plugin must pass, run against its CloudProviderService client.
// Import it from plugin tests only. It never imports the host, so a plugin in
// any package can run it against its own fake API server.
package cloudcontract

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

// Patterns mirror what the host accepts, so a plugin that passes them is never refused later.
var (
	idPattern    = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._:/@-]{0,127}$`)
	fieldPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	slugPattern  = lazyre.New(`^[a-z0-9][a-z0-9-]{0,63}$`)
	curPattern   = regexp.MustCompile(`^[A-Z]{3}$`)
)

const (
	callTimeout  = 10 * time.Second
	readyTimeout = 5 * time.Second
	minSecretLen = 4
)

// Target is one plugin under test.
type Target struct {
	Client pluginpb.CloudProviderServiceClient
	// Credential works for every call. BadCredential must be refused and should
	// be distinctive text, so a leak is easy to see.
	Credential, BadCredential []byte
	// CreateCalls reports how many CreateServer requests the plugin has received.
	CreateCalls func() int
	// HostCreateTimeout creates a server through the host adapter with a
	// credential that makes the plugin hang, and returns the adapter's error.
	// Optional: without it the one create check is skipped.
	HostCreateTimeout func(ctx context.Context, provisionID string) error
}

// Check is one named behaviour. A nil error is a pass.
type Check struct {
	Name string
	Run  func(ctx context.Context, tg Target) error
}

// Checks is the shared table.
func Checks() []Check {
	// ref: 0e7e515714b3
	return []Check{
		{"validate_rejects_bad_credential_and_never_echoes_it", checkValidate},
		{"describe_fields_valid", checkDescribe},
		{"catalog_ids_valid", checkCatalog},
		{"prices_are_integer_micros_with_currency", checkPrices},
		{"create_idempotent_by_host_tag", checkCreateIdempotent},
		{"get_and_delete_idempotent", checkGetDelete},
		{"list_by_tag_finds_created_servers", checkListByTag},
		{"errors_never_contain_the_credential", checkNoLeak},
		{"host_create_timeout_reaches_plugin_once", checkCreateOnce},
		{"readiness_checks_valid_or_unimplemented", checkReadiness},
		{"prepare_is_idempotent_and_rejects_unknown_ids", checkPrepare},
	}
}

// Run runs every check as a subtest.
func Run(t *testing.T, tg Target) {
	t.Helper()
	for _, c := range Checks() {
		t.Run(c.Name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 4*callTimeout)
			defer cancel()
			if err := c.Run(ctx, tg); err != nil {
				if errors.Is(err, errSkip) {
					t.Skip(err.Error())
				}
				t.Error(err)
			}
		})
	}
}

var errSkip = errors.New("not configured for this target")

// Dial serves srv on an in memory listener and returns a client for it, so a
// plugin's service is exercised through real gRPC encoding.
func Dial(t testing.TB, srv pluginpb.CloudProviderServiceServer) pluginpb.CloudProviderServiceClient {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	s := grpc.NewServer()
	pluginpb.RegisterCloudProviderServiceServer(s, srv)
	go func() { _ = s.Serve(lis) }()
	conn, err := grpc.NewClient("passthrough:///cloudcontract", grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(); s.Stop() })
	return pluginpb.NewCloudProviderServiceClient(conn)
}

// leakForms are the encodings the host redactor also removes.
func leakForms(cred []byte) []string {
	s := string(cred)
	if len(s) < minSecretLen {
		return nil
	}
	b := cred
	forms := []string{
		s, base64.StdEncoding.EncodeToString(b), base64.URLEncoding.EncodeToString(b),
		base64.RawStdEncoding.EncodeToString(b), base64.RawURLEncoding.EncodeToString(b),
		url.QueryEscape(s), url.PathEscape(s), hex.EncodeToString(b), strings.ToUpper(hex.EncodeToString(b)),
	}
	if q, err := json.Marshal(s); err == nil && len(q) > 2 {
		forms = append(forms, string(q[1:len(q)-1]))
	}
	return forms
}

// leaked names the first place text carries the credential in any form. The text itself is never returned.
func leaked(creds [][]byte, where string, texts ...string) error {
	for _, tx := range texts {
		for _, c := range creds {
			for _, f := range leakForms(c) {
				if f != "" && strings.Contains(tx, f) {
					return fmt.Errorf("%s carries the credential", where)
				}
			}
		}
	}
	return nil
}

func hidden(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return true
		}
	}
	return false
}

type scene struct {
	region, size string
	tags         int
}

func (tg Target) scene(ctx context.Context) (scene, error) {
	r, err := tg.Client.ListRegions(ctx, &pluginpb.ListCloudRegionsRequest{Credential: tg.Credential})
	if err != nil || len(r.GetRegions()) == 0 {
		return scene{}, fmt.Errorf("ListRegions gave no region: %w", err)
	}
	region := r.GetRegions()[0].GetId()
	z, err := tg.Client.ListSizes(ctx, &pluginpb.ListCloudSizesRequest{Credential: tg.Credential, Region: region})
	if err != nil || len(z.GetSizes()) == 0 {
		return scene{}, fmt.Errorf("ListSizes gave no size: %w", err)
	}
	return scene{region: region, size: z.GetSizes()[0].GetId()}, nil
}

var tagSeq int

func (tg Target) create(ctx context.Context, sc scene, tag string) (*pluginpb.CreateCloudServerResponse, error) {
	return tg.Client.CreateServer(ctx, &pluginpb.CreateCloudServerRequest{
		Credential: tg.Credential, Region: sc.region, Size: sc.size, Name: "kit-" + tag, UserData: "#cloud-config",
		ProvisionId: tag, Tags: []string{tag},
	})
}

func newTag(name string) string {
	tagSeq++
	return fmt.Sprintf("kit-%s-%d", name, tagSeq)
}

func (tg Target) cleanup(tag string) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	l, err := tg.Client.ListServersByTag(ctx, &pluginpb.ListCloudServersByTagRequest{Credential: tg.Credential, Tag: tag})
	if err != nil {
		return
	}
	for _, s := range l.GetServers() {
		_, _ = tg.Client.DeleteServer(ctx, &pluginpb.DeleteCloudServerRequest{Credential: tg.Credential, ServerId: s.GetServerId()})
	}
}

func checkValidate(ctx context.Context, tg Target) error {
	bad, err := tg.Client.ValidateCredential(ctx, &pluginpb.ValidateCredentialRequest{Credential: tg.BadCredential})
	if err == nil && bad.GetOk() {
		return errors.New("a bad credential validated")
	}
	creds := [][]byte{tg.BadCredential, tg.Credential}
	if err != nil {
		if e := leaked(creds, "the validate error", err.Error()); e != nil {
			return e
		}
	} else if e := leaked(creds, "the validate detail", bad.GetDetail()); e != nil {
		return e
	}
	good, err := tg.Client.ValidateCredential(ctx, &pluginpb.ValidateCredentialRequest{Credential: tg.Credential})
	if err != nil || !good.GetOk() {
		return fmt.Errorf("the good credential was refused: %w", err)
	}
	return leaked(creds, "the validate detail", good.GetDetail())
}

func checkDescribe(ctx context.Context, tg Target) error {
	d, err := tg.Client.DescribeProvider(ctx, &pluginpb.DescribeProviderRequest{})
	if err != nil {
		return err
	}
	switch {
	case !idPattern.MatchString(d.GetId()):
		return errors.New("provider id is not a valid id")
	case d.GetDisplayName() == "" || len(d.GetDisplayName()) > 80 || hidden(d.GetDisplayName()):
		return errors.New("display name must be 1 to 80 characters of plain text")
	case !slugPattern.MatchString(d.GetLogoSlug()):
		return errors.New("logo slug must be a lowercase library slug")
	case d.GetContractVersion() < 1 || d.GetContractVersion() > 2:
		return fmt.Errorf("contract version %d is not one this kit knows", d.GetContractVersion())
	case len(d.GetCredentialFields()) == 0 || len(d.GetCredentialFields()) > 12:
		return errors.New("a provider declares 1 to 12 credential fields")
	}
	seen, secret := map[string]bool{}, false
	for _, f := range d.GetCredentialFields() {
		if !fieldPattern.MatchString(f.GetName()) || seen[f.GetName()] {
			return fmt.Errorf("credential field name %q is invalid or repeated", f.GetName())
		}
		seen[f.GetName()] = true
		secret = secret || f.GetSecret()
		if len(f.GetLabel()) > 80 || len(f.GetPlaceholder()) > 120 || hidden(f.GetLabel()+f.GetPlaceholder()) {
			return fmt.Errorf("credential field %q has an unusable label or placeholder", f.GetName())
		}
	}
	if !secret {
		return errors.New("at least one credential field must be marked secret")
	}
	return nil
}

func checkCatalog(ctx context.Context, tg Target) error {
	sc, err := tg.scene(ctx)
	if err != nil {
		return err
	}
	rs, _ := tg.Client.ListRegions(ctx, &pluginpb.ListCloudRegionsRequest{Credential: tg.Credential})
	for _, r := range rs.GetRegions() {
		if !idPattern.MatchString(r.GetId()) || hidden(r.GetName()) {
			return fmt.Errorf("region %q is invalid", r.GetId())
		}
	}
	im, err := tg.Client.ListImages(ctx, &pluginpb.ListCloudImagesRequest{Credential: tg.Credential, Region: sc.region})
	if err != nil || len(im.GetImages()) == 0 {
		return fmt.Errorf("ListImages gave no image: %w", err)
	}
	for _, i := range im.GetImages() {
		if !idPattern.MatchString(i.GetId()) || hidden(i.GetName()) {
			return fmt.Errorf("image %q is invalid", i.GetId())
		}
	}
	return nil
}

func checkPrices(ctx context.Context, tg Target) error {
	sc, err := tg.scene(ctx)
	if err != nil {
		return err
	}
	z, err := tg.Client.ListSizes(ctx, &pluginpb.ListCloudSizesRequest{Credential: tg.Credential, Region: sc.region})
	if err != nil {
		return err
	}
	for _, s := range z.GetSizes() {
		p := s.GetMonthlyPrice()
		micros := p * 1e6
		if !idPattern.MatchString(s.GetId()) || math.IsNaN(p) || math.IsInf(p, 0) || p <= 0 || math.Abs(micros-math.Round(micros)) > 1e-3 {
			return fmt.Errorf("size %q needs a positive price that is a whole number of micros", s.GetId())
		}
		if !curPattern.MatchString(s.GetCurrency()) || s.GetVcpu() == 0 || s.GetMemoryMb() == 0 || s.GetDiskGb() == 0 {
			return fmt.Errorf("size %q needs a currency code and real resources", s.GetId())
		}
	}
	return nil
}

func checkCreateIdempotent(ctx context.Context, tg Target) error {
	sc, err := tg.scene(ctx)
	if err != nil {
		return err
	}
	tag := newTag("idem")
	defer tg.cleanup(tag)
	first, err := tg.create(ctx, sc, tag)
	if err != nil {
		return fmt.Errorf("first create: %w", err)
	}
	second, err := tg.create(ctx, sc, tag)
	if err != nil && status.Code(err) != codes.AlreadyExists {
		return fmt.Errorf("second create must return the same server or already exists: %w", err)
	}
	if err == nil && second.GetServerId() != first.GetServerId() {
		return errors.New("the same tag created a second server")
	}
	l, err := tg.Client.ListServersByTag(ctx, &pluginpb.ListCloudServersByTagRequest{Credential: tg.Credential, Tag: tag})
	if err != nil {
		return err
	}
	if len(l.GetServers()) != 1 {
		return fmt.Errorf("tag holds %d servers, want exactly 1", len(l.GetServers()))
	}
	return nil
}

func (tg Target) state(ctx context.Context, id string) (pluginpb.CloudServerState, error) {
	r, err := tg.Client.GetServer(ctx, &pluginpb.GetCloudServerRequest{Credential: tg.Credential, ServerId: id})
	if status.Code(err) == codes.NotFound {
		return pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE, nil
	}
	return r.GetState(), err
}

func checkGetDelete(ctx context.Context, tg Target) error {
	sc, err := tg.scene(ctx)
	if err != nil {
		return err
	}
	tag := newTag("del")
	defer tg.cleanup(tag)
	c, err := tg.create(ctx, sc, tag)
	if err != nil {
		return err
	}
	id := c.GetServerId()
	deadline := time.Now().Add(readyTimeout)
	for {
		st, err := tg.state(ctx, id)
		if err != nil {
			return err
		}
		if st == pluginpb.CloudServerState_CLOUD_SERVER_STATE_RUNNING {
			break
		}
		if st != pluginpb.CloudServerState_CLOUD_SERVER_STATE_PENDING || time.Now().After(deadline) {
			return fmt.Errorf("a created server must become running, state is %s", st)
		}
		time.Sleep(10 * time.Millisecond)
	}
	for i := range 2 {
		if _, err := tg.Client.DeleteServer(ctx, &pluginpb.DeleteCloudServerRequest{Credential: tg.Credential, ServerId: id}); err != nil {
			return fmt.Errorf("delete %d of the same server must succeed: %w", i+1, err)
		}
	}
	if st, err := tg.state(ctx, id); err != nil || st != pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE {
		return fmt.Errorf("a deleted server must read as gone: %v %w", st, err)
	}
	if _, err := tg.Client.DeleteServer(ctx, &pluginpb.DeleteCloudServerRequest{Credential: tg.Credential, ServerId: "kit-never-existed"}); err != nil {
		return fmt.Errorf("delete of a server that never existed must succeed: %w", err)
	}
	return nil
}

func checkListByTag(ctx context.Context, tg Target) error {
	sc, err := tg.scene(ctx)
	if err != nil {
		return err
	}
	tag := newTag("tag")
	defer tg.cleanup(tag)
	c, err := tg.create(ctx, sc, tag)
	if err != nil {
		return err
	}
	l, err := tg.Client.ListServersByTag(ctx, &pluginpb.ListCloudServersByTagRequest{Credential: tg.Credential, Tag: tag})
	if err != nil {
		return err
	}
	for _, s := range l.GetServers() {
		if s.GetServerId() == c.GetServerId() {
			return nil
		}
	}
	return errors.New("ListServersByTag did not find the server it just created")
}

func checkNoLeak(ctx context.Context, tg Target) error {
	creds := [][]byte{tg.BadCredential, tg.Credential}
	sc, err := tg.scene(ctx)
	if err != nil {
		return err
	}
	var texts []string
	note := func(err error) {
		if err != nil {
			texts = append(texts, err.Error())
		}
	}
	for _, cred := range creds {
		_, err = tg.Client.ListRegions(ctx, &pluginpb.ListCloudRegionsRequest{Credential: cred})
		note(err)
		_, err = tg.Client.ListSizes(ctx, &pluginpb.ListCloudSizesRequest{Credential: cred, Region: "kit-no-such-region"})
		note(err)
		_, err = tg.Client.ListImages(ctx, &pluginpb.ListCloudImagesRequest{Credential: cred, Region: "kit-no-such-region"})
		note(err)
		_, err = tg.Client.CreateServer(ctx, &pluginpb.CreateCloudServerRequest{Credential: cred, Region: "kit-no-such-region", Size: sc.size, ProvisionId: newTag("leak")})
		note(err)
		_, err = tg.Client.CreateServer(ctx, &pluginpb.CreateCloudServerRequest{Credential: cred})
		note(err)
		g, err := tg.Client.GetServer(ctx, &pluginpb.GetCloudServerRequest{Credential: cred, ServerId: "kit-never-existed"})
		note(err)
		texts = append(texts, g.GetDetail())
		_, err = tg.Client.DeleteServer(ctx, &pluginpb.DeleteCloudServerRequest{Credential: cred, ServerId: "kit-never-existed"})
		note(err)
		_, err = tg.Client.ListServersByTag(ctx, &pluginpb.ListCloudServersByTagRequest{Credential: cred, Tag: "kit-never-used"})
		note(err)
	}
	return leaked(creds, "an error or detail", texts...)
}

func checkCreateOnce(ctx context.Context, tg Target) error {
	if tg.HostCreateTimeout == nil || tg.CreateCalls == nil {
		return fmt.Errorf("%w: needs HostCreateTimeout and CreateCalls", errSkip)
	}
	before := tg.CreateCalls()
	if err := tg.HostCreateTimeout(ctx, newTag("once")); err == nil {
		return errors.New("a create that hangs must fail")
	}
	if n := tg.CreateCalls() - before; n != 1 {
		return fmt.Errorf("%d create calls reached the plugin, want exactly 1", n)
	}
	return nil
}

var checkIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// checkReadiness accepts Unimplemented: readiness is optional.
func checkReadiness(ctx context.Context, tg Target) error {
	sc, err := tg.scene(ctx)
	if err != nil {
		return err
	}
	r, err := tg.Client.DescribeReadiness(ctx, &pluginpb.DescribeReadinessRequest{Credential: tg.Credential, Region: sc.region})
	if status.Code(err) == codes.Unimplemented {
		return nil
	}
	if err != nil {
		return err
	}
	if len(r.GetChecks()) > 24 {
		return errors.New("a plugin reports at most 24 readiness checks")
	}
	seen := map[string]bool{}
	for _, c := range r.GetChecks() {
		switch {
		case !checkIDPattern.MatchString(c.GetId()) || seen[c.GetId()]:
			return fmt.Errorf("readiness check id %q must be unique snake_case", c.GetId())
		case c.GetLabel() == "" || len(c.GetLabel()) > 80 || hidden(c.GetLabel()) || hidden(c.GetDetail()) || len(c.GetDetail()) > 200:
			return fmt.Errorf("readiness check %q needs a short plain label and detail", c.GetId())
		case c.GetState() == pluginpb.ReadinessState_READINESS_STATE_UNSPECIFIED || c.GetFix() == pluginpb.ReadinessFix_READINESS_FIX_UNSPECIFIED:
			return fmt.Errorf("readiness check %q needs a state and a fix", c.GetId())
		case c.GetManualUrl() != "" && !strings.HasPrefix(c.GetManualUrl(), "https://"):
			return fmt.Errorf("readiness check %q manual_url must be https", c.GetId())
		}
		seen[c.GetId()] = true
		if err := leaked([][]byte{tg.Credential}, "readiness "+c.GetId(), c.GetLabel(), c.GetDetail()); err != nil {
			return err
		}
	}
	return nil
}

// checkPrepare runs prepare twice: the second call may create nothing.
func checkPrepare(ctx context.Context, tg Target) error {
	sc, err := tg.scene(ctx)
	if err != nil {
		return err
	}
	d, err := tg.Client.DescribeReadiness(ctx, &pluginpb.DescribeReadinessRequest{Credential: tg.Credential, Region: sc.region})
	if status.Code(err) == codes.Unimplemented {
		return nil
	}
	if err != nil {
		return err
	}
	req := &pluginpb.PrepareAccountRequest{Credential: tg.Credential, Region: sc.region}
	for _, c := range d.GetChecks() {
		if c.GetFix() == pluginpb.ReadinessFix_READINESS_FIX_PREPARE {
			req.CheckIds = append(req.CheckIds, c.GetId())
		}
	}
	if _, err := tg.Client.PrepareAccount(ctx, &pluginpb.PrepareAccountRequest{Credential: tg.Credential, Region: sc.region, CheckIds: []string{"no_such_check_x"}}); status.Code(err) != codes.InvalidArgument {
		return fmt.Errorf("an unknown check id must be InvalidArgument, got: %w", err)
	}
	if _, err := tg.Client.PrepareAccount(ctx, req); err != nil {
		return err
	}
	again, err := tg.Client.PrepareAccount(ctx, req)
	if err != nil {
		return err
	}
	for _, r := range again.GetResults() {
		if len(r.GetCreatedIds()) > 0 {
			return fmt.Errorf("prepare is not idempotent: second call created %v", r.GetCreatedIds())
		}
	}
	return nil
}
