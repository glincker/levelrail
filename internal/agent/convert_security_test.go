package agent

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/experimental"
)

func TestContainerSpecSecurityFieldsRoundTrip(t *testing.T) {
	in := docker.ContainerSpec{
		Name: "b", Image: "i", UsernsMode: "auto", SecurityOpt: []string{"seccomp=unconfined"},
		Devices: []string{"/dev/fuse"}, User: "1000:1000",
		BindMounts: []docker.BindMount{{HostPath: "/run/x", ContainerPath: "/run/y", ReadOnly: true}},
	}
	raw, err := proto.Marshal(containerSpecToPB(in))
	if err != nil {
		t.Fatal(err)
	}
	var pb agentpb.ContainerSpec
	if err := proto.Unmarshal(raw, &pb); err != nil {
		t.Fatal(err)
	}
	if out := containerSpecFromPB(&pb); !reflect.DeepEqual(out, in) {
		t.Fatalf("round trip: %+v", out)
	}
}

func TestOldAgentSpecWithoutNewFieldsDecodes(t *testing.T) {
	raw, err := proto.Marshal(&agentpb.ContainerSpec{Name: "a", Image: "i"})
	if err != nil {
		t.Fatal(err)
	}
	var pb agentpb.ContainerSpec
	if err := proto.Unmarshal(raw, &pb); err != nil {
		t.Fatal(err)
	}
	if got := containerSpecFromPB(&pb); got.NeedsSecurityCapability() {
		t.Fatalf("plain spec needs capability: %+v", got)
	}
}

func TestCreateRefusedForAgentWithoutCapability(t *testing.T) {
	tr := newGRPCTransport(nil)
	_, err := tr.Create(context.Background(), docker.ContainerSpec{Name: "b", Devices: []string{"/dev/fuse"}})
	if !errors.Is(err, ErrAgentLacksCapability) {
		t.Fatalf("err %v", err)
	}
	tr.caps.store([]string{CapContainerSpecSecurity})
	if !tr.caps.has(CapContainerSpecSecurity) {
		t.Fatal("capability not recorded")
	}
}

// declaredCapabilities reads every Cap* string const from the package source so a new
// capability is checked without a second hand edit here.
func declaredCapabilities(t *testing.T) map[string]string {
	t.Helper()
	fset := token.NewFileSet()
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for _, sp := range gd.Specs {
				vs := sp.(*ast.ValueSpec)
				for i, n := range vs.Names {
					if i >= len(vs.Values) {
						continue
					}
					lit, isLit := vs.Values[i].(*ast.BasicLit)
					if strings.HasPrefix(n.Name, "Cap") && isLit && lit.Kind == token.STRING {
						out[n.Name] = strings.Trim(lit.Value, `"`)
					}
				}
			}
		}
	}
	return out
}

// gatedCapabilities are declared but advertised only behind a flag, so the default list omits them.
// CapK8sRelay is advertised only by the in-cluster agent binary, never by the node agent.
var gatedCapabilities = map[string]bool{"CapIngressTunnel": true, "CapK8sRelay": true}

func TestLocalAgentInfoAdvertisesSecurityCapability(t *testing.T) {
	t.Setenv(experimental.EnvVar, "")
	experimental.Reset()
	defer experimental.Reset()
	caps := LocalAgentInfo().GetCapabilities()
	declared := declaredCapabilities(t)
	if len(declared) == 0 {
		t.Fatal("found no Cap* constants in internal/agent, the scan is broken")
	}
	for name, value := range declared {
		has := slices.Contains(caps, value)
		switch {
		case gatedCapabilities[name] && has:
			t.Errorf("%s (%q) is advertised without its flag: gate it in agentCapabilities (internal/agent/tunnel.go)", name, value)
		case !gatedCapabilities[name] && !has:
			t.Errorf("%s (%q) is declared but not advertised: add it to agentCapabilities in internal/agent/tunnel.go, or add it to gatedCapabilities in internal/agent/convert_security_test.go if a flag gates it", name, value)
		}
	}
	seen := map[string]bool{}
	for _, c := range caps {
		if seen[c] {
			t.Errorf("capability %q advertised twice, fix agentCapabilities in internal/agent/tunnel.go", c)
		}
		seen[c] = true
	}
}

func TestRegistryBearerRoundTripAndOlderAgent(t *testing.T) {
	in := docker.ContainerSpec{Name: "b", Image: "i", RegistryAuth: &docker.RegistryAuth{Bearer: "tok"}}
	got := containerSpecFromPB(containerSpecToPB(in))
	if got.RegistryAuth == nil || got.RegistryAuth.Bearer != "tok" {
		t.Fatalf("bearer lost on the wire: %+v", got.RegistryAuth)
	}
	if containerSpecFromPB(containerSpecToPB(docker.ContainerSpec{Name: "b"})).RegistryAuth != nil {
		t.Fatal("no bearer must stay no auth")
	}
}
