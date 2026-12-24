package vmruntime

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime/guest"
)

func answers(ips ...string) Resolver {
	return func(context.Context, string) ([]netip.Addr, error) {
		var out []netip.Addr
		for _, ip := range ips {
			out = append(out, netip.MustParseAddr(ip))
		}
		return out, nil
	}
}

func TestParsePrivateHostTakesOneExactHostAndPort(t *testing.T) {
	for in, want := range map[string]string{"10.1.2.3:443": "10.1.2.3:443", " Git.Corp.Example.:22 ": "git.corp.example:22", "artifactory:8081": "artifactory:8081"} {
		h, err := ParsePrivateHost(in)
		if err != nil || h.String() != want {
			t.Errorf("%q: %v %v", in, h, err)
		}
	}
	for _, in := range []string{
		"", "10.0.0.1", "git.corp", "10.0.0.0/8:443", "*.corp:443", "*:443", "git.corp:*", "git.corp:0", "git.corp:70000", "git.corp:22-90",
		"localhost:80", "a.localhost:80", "host.docker.internal:80", "host.lima.internal:80", "metadata.google.internal:80",
		"2130706433:80", "0x7f000001:80", "127.1:80", "0x7f.1:80", "010.0.0.1:80", "[::1]:80", "[::ffff:10.0.0.1]:80", "[fd00::1]:80",
		"a b:80", "x\ny:80", "x;drop:80", "-x:80", "x}:80", "user@git.corp:443",
	} {
		if h, err := ParsePrivateHost(in); err == nil {
			t.Errorf("%q was accepted as %v", in, h)
		}
	}
}

func TestPinRefusesDangerousAnswers(t *testing.T) {
	own := []netip.Addr{netip.MustParseAddr("192.168.1.20")}
	for _, bad := range []string{
		"127.0.0.1", "0.0.0.0", "169.254.169.254", "224.0.0.1", "192.168.5.2", "192.168.5.15", "172.28.0.1", "172.31.255.1",
		"100.100.100.200", "100.100.100.100", "10.99.98.2", "10.99.99.1", "192.168.1.20", "::1", "fe80::1", "::ffff:127.0.0.1", "::ffff:169.254.169.254",
	} {
		// One bad answer beside a good one refuses the name, which is what a rebinding answer looks like.
		if pins, err := Pin(context.Background(), "git.corp", answers("10.0.0.5", bad), own); err == nil {
			t.Errorf("%s accepted: %v", bad, pins)
		}
	}
	pins, err := Pin(context.Background(), "git.corp", answers("10.0.0.6", "8.8.8.8", "10.0.0.5", "::ffff:10.0.0.5", "fd00::1", "100.64.0.9"), own)
	if want := []netip.Addr{netip.MustParseAddr("10.0.0.5"), netip.MustParseAddr("10.0.0.6"), netip.MustParseAddr("100.64.0.9")}; err != nil || !slices.Equal(pins, want) {
		t.Fatalf("pins %v err %v", pins, err)
	}
	if pins, err := Pin(context.Background(), "x", answers("8.8.8.8"), own); err != nil || len(pins) != 0 {
		t.Fatalf("public only: %v %v", pins, err)
	}
}

func TestSettingsFileCannotSmuggleARange(t *testing.T) {
	l, err := Limits(func(string) (string, bool) { return "", false }, 16384, 8, "/h", "/d")
	if err != nil {
		t.Fatal(err)
	}
	base := Settings{MemoryMiB: 3072, CPUs: 2, DiskGiB: 30, DashboardPort: 18080, IngressPort: 18880}
	if err := base.Validate(l); err != nil {
		t.Fatal(err)
	}
	pin := func(h string, ips ...string) PrivateHost {
		a, _ := answers(ips...)(context.Background(), "")
		return PrivateHost{Host: h, Port: 443, Pins: a}
	}
	for name, h := range map[string]PrivateHost{
		"gateway pin": pin("git.corp", "192.168.5.2"), "public pin": pin("git.corp", "8.8.8.8"), "metadata": pin("git.corp", "169.254.169.254"),
		"literal pinned elsewhere": pin("10.0.0.5", "10.0.0.6"), "upper case": pin("Git.corp", "10.0.0.5"), "no port": {Host: "git.corp"},
	} {
		s := base
		s.PrivateHosts = []PrivateHost{h}
		if s.Validate(l) == nil {
			t.Errorf("%s accepted", name)
		}
	}
	s := base
	for i := range DefaultPrivateHostsMax + 1 {
		s.PrivateHosts = append(s.PrivateHosts, pin(fmt.Sprintf("h%d.corp", i), "10.0.0.5"))
	}
	if s.Validate(l) == nil {
		t.Error("limit not enforced")
	}
}

func TestProxyCredentialsStayOutOfSettingsAndErrors(t *testing.T) {
	const pw = "s3cr3t'\"$(x) {{.User}}%" //nolint:gosec // made up for this test
	raw := "http://me:" + escapeUserinfo(pw) + "@proxy.corp:3128/"
	p, secret, err := ParseProxy(raw)
	if err != nil || !p.Authenticated || p.Address() != "http://proxy.corp:3128" {
		t.Fatalf("%+v %v", p, err)
	}
	if strings.ContainsAny(secret.Reveal(), "'\"$( {") {
		t.Fatal("the URL is not inert")
	}
	js, _ := json.Marshal(map[string]any{"p": p, "s": secret})
	if out := string(js) + fmt.Sprintf("%v %+v %#v %s %q", secret, secret, secret, secret, guest.Network{ProxyURL: secret}); strings.Contains(out, "s3cr3t") {
		t.Fatalf("leaked: %s", out)
	}
	for _, bad := range []string{
		"http://me:s3cr3t@127.0.0.1:3128", "http://me:s3cr3t@localhost:3128", "http://me:s3cr3t@proxy.corp", "socks5://me:s3cr3t@proxy.corp:1",
		"http://me:s3cr3t@proxy.corp:1/x", "http://me:s3cr3t@proxy.corp:1?x", "http://me:s3cr3t%zz@proxy.corp:1", "http://me:s3cr3t%0a@proxy.corp:1", "s3cr3t",
	} {
		if _, _, err := ParseProxy(bad); err == nil || strings.Contains(err.Error(), "s3cr3t") {
			t.Errorf("%q: err %v", bad, err)
		}
	}

	dir := t.TempDir()
	if err := os.WriteFile(ProxyPath(dir), []byte(secret.Reveal()), 0o600); err != nil {
		t.Fatal(err)
	}
	var n guest.Network
	if err := (Settings{Proxy: &p}).LoadNetworkSecrets(dir, &n); err != nil || n.ProxyURL.Reveal() != secret.Reveal() {
		t.Fatalf("round trip: %v", err)
	}
	other := p
	other.Host = "evil.corp"
	if err := (Settings{Proxy: &other}).LoadNetworkSecrets(dir, &n); err == nil {
		t.Fatal("credentials were given to another proxy")
	}
}

func testCert(t *testing.T, ca bool) ([]byte, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Corp"}, NotAfter: time.Now().Add(time.Hour), IsCA: ca, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	k, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: k})
}

func TestCompanyCAFile(t *testing.T) {
	ca, key := testCert(t, true)
	leaf, _ := testCert(t, false)
	path := filepath.Join(t.TempDir(), "ca.pem")
	write := func(b []byte) {
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(slices.Concat([]byte("# note\nLR_EOF_CA\n"), ca, ca))
	body, info, err := ReadCompanyCA(path)
	if err != nil || info.Certificates != 1 || string(body) != string(ca) {
		t.Fatalf("%+v %v", info, err)
	}
	for name, b := range map[string][]byte{"key": slices.Concat(ca, key), "leaf": leaf, "empty": nil, "text": []byte("x"), "big": make([]byte, companyCAMaxSize+1)} {
		write(b)
		if _, _, err := ReadCompanyCA(path); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
