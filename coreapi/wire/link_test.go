package wire

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/coreapi/corev1"
)

func TestLinkMessagesRoundTrip(t *testing.T) {
	start := api.LinkStart{ListenAddresses: []string{"10.0.0.1:7443"}, Limits: api.LinkLimits{MaxMessageBytes: 1, MaxStateBytes: 2, MaxInflight: 3},
		Links: []api.LinkState{{LinkID: "l1", State: []byte{0, 255}, Version: 4, Phase: api.LinkPhaseActive}}}
	raw, err := proto.Marshal(ToLinkStart(start))
	if err != nil {
		t.Fatal(err)
	}
	var back corev1.LinkStartRequest
	if err := proto.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if got := FromLinkStart(&back); !reflect.DeepEqual(got, start) {
		t.Fatalf("start: %+v", got)
	}
	st := api.LinkStatus{ServerVersion: "2", ObservedAtUnix: 9, Truncated: true, Nodes: []api.LinkNodeStatus{{Name: "n", Online: true}},
		Apps: []api.LinkAppStatus{{Project: "p", Name: "a", Health: "healthy", Version: "v", LastDeployAtUnix: 8, LastDeployResult: "ok"}}}
	if got := FromLinkStatus(ToLinkStatus(st)); !reflect.DeepEqual(got, st) {
		t.Fatalf("status: %+v", got)
	}
	d := api.LinkDeploy{LinkID: "l", DeployID: "d", Project: "p", App: "a", GitRef: "r", ImageDigest: "i", ExpiresAtUnix: 1, UserLabel: "u"}
	if got := FromLinkDeploy(ToLinkDeploy(d)); got != d {
		t.Fatalf("deploy: %+v", got)
	}
	ev := api.LinkEvent{Kind: api.LinkEventPairingReady, Detail: "x", Pairing: &api.LinkPairing{Phrase: "a b", PeerName: "n", PeerAddress: "h", PeerKeyHash: "k", ExpiresAtUnix: 7}}
	if got := FromLinkEvent(ToLinkEvent(ev)); !reflect.DeepEqual(got, ev) {
		t.Fatalf("event: %+v", got)
	}
}

func TestLinkErrorsKeepCodesAndHideInternals(t *testing.T) {
	var le *api.LinkError
	if err := LinkErrorFromStatus(LinkStatusError(&api.LinkError{Code: api.LinkCodeExpired, Message: "late"})); !errors.As(err, &le) || le.Code != api.LinkCodeExpired || le.Message != "late" {
		t.Fatalf("typed: %v", err)
	}
	if p := ToLinkError(errors.New("open /var/lib/x")); p.GetCode() != api.LinkCodeInternal || p.GetMessage() != "" {
		t.Fatalf("untyped error leaked: %v", p)
	}
	if err := LinkErrorFromStatus(errors.New("boom")); !errors.As(err, &le) || le.Code != api.LinkCodeUnavailable {
		t.Fatalf("plain: %v", err)
	}
	if err := FromLinkError(&corev1.LinkError{Code: "new", Message: strings.Repeat("x", 999)}); !errors.As(err, &le) || le.Code != api.LinkCodeInternal || len(le.Message) != maxLinkErrorText {
		t.Fatalf("unknown code: %v", err)
	}
}

// A link must have no field that could carry credentials, environment values or shell access.
func TestLinkSchemaHasNoSensitiveFields(t *testing.T) {
	banned := []string{"secret", "env", "token", "password", "cookie", "credential", "private", "master", "exec", "command", "volume", "backup", "setting"}
	allowed := map[string]bool{"LinkAcceptInvitationRequest.allow_private_address": true}
	msgs := corev1.File_proto_core_v1_link_proto.Messages()
	for i := range msgs.Len() {
		checkLinkMessage(t, msgs.Get(i), banned, allowed)
	}
}

func checkLinkMessage(t *testing.T, m protoreflect.MessageDescriptor, banned []string, allowed map[string]bool) {
	t.Helper()
	for i := range m.Fields().Len() {
		f := m.Fields().Get(i)
		id := string(m.Name()) + "." + string(f.Name())
		for _, b := range banned {
			if strings.Contains(string(f.Name()), b) && !allowed[id] {
				t.Errorf("%s must not exist in the link contract", id)
			}
		}
		if f.Kind() == protoreflect.BytesKind && f.Name() != "state" {
			t.Errorf("%s: only the state blob may be opaque bytes", id)
		}
	}
}
