package proxyrepo

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/docker"
)

// Runtime is the part of the local container runtime the checker uses.
type Runtime interface {
	Create(ctx context.Context, spec docker.ContainerSpec) (string, error)
	Start(ctx context.Context, id string) error
	Exec(ctx context.Context, containerID string, cmd []string) (io.ReadCloser, error)
	ExecWithInput(ctx context.Context, containerID string, cmd []string, stdin io.Reader) (io.ReadCloser, error)
	Remove(ctx context.Context, id string, force bool) error
}

// CheckConfig are the checker's limits and pinned images.
type CheckConfig struct {
	Images      map[Engine]string
	MemoryBytes int64
	NanoCPUs    int64
	Timeout     time.Duration
}

// CheckResult is the evidence from one check.
type CheckResult struct {
	Verdict  Verdict
	Findings []Finding
	Output   string
	Image    string
}

const (
	checkUser      = "65534:65534"
	checkPids      = 64
	maxCheckOutput = 32 << 10
	repoDir        = "/tmp/repo"
)

func couldNot(image, msg, output string) CheckResult {
	// ref: 95b32337fd7d
	return CheckResult{Verdict: VerdictCouldNotCheck, Image: image, Output: output, Findings: []Finding{{Message: msg}}}
}

// containerSpec is the sandbox: no network, no volumes or host paths, no
// environment, read only root, non root, every capability dropped.
func containerSpec(name, image string, cfg CheckConfig, hosts []string) docker.ContainerSpec {
	extra := make([]string, 0, len(hosts))
	for _, h := range hosts {
		extra = append(extra, h+":127.0.0.1")
	}
	return docker.ContainerSpec{
		Name:  name,
		Image: image,
		// The sleep bounds a container left behind by a control plane that died.
		Entrypoint:  []string{"sleep"},
		Command:     []string{strconv.Itoa(int(cfg.Timeout.Seconds()) + 60)},
		User:        checkUser,
		NetworkMode: "none",
		ExtraHosts:  extra,
		Hardened:    true,
		PidsLimit:   checkPids,
		AutoRemove:  true,
		Tmpfs:       []string{"/var/run:mode=1777,size=1m", "/var/cache/nginx:mode=1777,size=4m"},
		Resources:   &docker.Resources{MemoryBytes: cfg.MemoryBytes, SwapMemoryBytes: cfg.MemoryBytes, NanoCPUs: cfg.NanoCPUs},
	}
}

// Check validates files without ever running anything from them outside the sandbox.
func Check(ctx context.Context, rt Runtime, cfg CheckConfig, engine Engine, files []File) CheckResult {
	if engine == EngineTraefik {
		return checkTraefik(files)
	}
	image := cfg.Images[engine]
	if rt == nil || image == "" {
		return couldNot(image, "no container runtime is available to run the check", "")
	}
	plan, ok := planCheck(engine, files)
	if !ok {
		return couldNot(image, "no "+string(engine)+" configuration files were found at this path", "")
	}
	if out := uncheckable(engine, files, plan); len(out) > 0 {
		res := couldNot(image, "the configuration uses something that cannot be checked safely, so the check was not run", "")
		res.Findings = append(res.Findings, out...)
		return res
	}
	ctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()

	// The marker stays out of the container name, which the checked files could read.
	var suffix, mark [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return couldNot(image, "could not name the check container", "")
	}
	if _, err := rand.Read(mark[:]); err != nil {
		return couldNot(image, "could not name the check container", "")
	}
	id, err := rt.Create(ctx, containerSpec("lr-proxycheck-"+hex.EncodeToString(suffix[:]), image, cfg, plan.hosts))
	if err != nil {
		return couldNot(image, "could not start the check sandbox (is Docker running and the checker image available?)", "")
	}
	defer func() { _ = docker.RemoveDetached(context.Background(), rt, id) }()
	if err := rt.Start(ctx, id); err != nil {
		return couldNot(image, "could not start the check container", "")
	}
	archive, err := buildArchive(files, plan)
	if err != nil {
		return couldNot(image, "could not prepare the files for the check", "")
	}
	rc, err := rt.ExecWithInput(ctx, id, []string{"tar", "-xf", "-", "-C", "/tmp"}, archive)
	if err == nil {
		err = drain(rc)
	}
	if err != nil {
		return couldNot(image, "could not copy the files into the check container", "")
	}
	marker := "lr-exit-" + hex.EncodeToString(mark[:]) + "="
	rc, err = rt.Exec(ctx, id, []string{"sh", "-c", plan.command + " 2>&1; echo \"" + marker + "$?\""})
	if err != nil {
		return couldNot(image, "could not run the check", "")
	}
	raw, err := io.ReadAll(io.LimitReader(rc, maxCheckOutput+1))
	_ = rc.Close()
	if err != nil {
		return couldNot(image, "the check did not finish in time", "")
	}
	out := strings.ToValidUTF8(string(raw), "?")
	if len(raw) > maxCheckOutput {
		return couldNot(image, "the check printed too much output to read its answer", repoPaths(out))
	}
	res := readResult(out, image, marker)
	if len(plan.hosts) > 0 {
		res.Output += "\nStand-in addresses were used, these names were not resolved: " + strings.Join(plan.hosts, ", ")
	}
	return res
}

// repoPaths rewrites sandbox paths to the paths the repository uses.
func repoPaths(s string) string { return strings.ReplaceAll(s, repoDir+"/", "") }

func drain(rc io.ReadCloser) error {
	_, err := io.Copy(io.Discard, rc)
	return errors.Join(err, rc.Close())
}

// Messages that the sandbox itself can cause (no network, no host files, low
// limits), so they cannot prove the configuration is broken.
var sandboxCauses = []string{
	"host not found", "could not resolve", "no such file or directory", "cannot load certificate",
	"permission denied", "read-only file system", "address not available", "cannot allocate memory",
	"unable to stat", "getpwnam", "getgrnam",
}

var (
	nginxLine   = regexp.MustCompile(`\[(?:emerg|crit|alert|error)\] (?:\d+#\d+: )?(.*?) in (/tmp/[^\s:]+):(\d+)`)
	haproxyLine = regexp.MustCompile(`\[(/tmp/[^\]\s:]+):(\d+)\]\s*:?\s*(.*)`)
)

func readResult(raw, image, marker string) CheckResult {
	i := strings.LastIndex(raw, marker)
	if i < 0 {
		return couldNot(image, "the check did not finish", strings.TrimSpace(raw))
	}
	out := strings.TrimSpace(raw[:i])
	code, err := strconv.Atoi(strings.TrimSpace(raw[i+len(marker):]))
	if err != nil {
		return couldNot(image, "the check did not finish", out)
	}
	if code == 0 {
		return CheckResult{Verdict: VerdictPassed, Output: repoPaths(out), Image: image}
	}
	var findings []Finding
	for _, line := range strings.Split(out, "\n") {
		if m := nginxLine.FindStringSubmatch(line); m != nil {
			n, _ := strconv.Atoi(m[3])
			findings = append(findings, Finding{File: strings.TrimPrefix(m[2], repoDir+"/"), Line: n, Message: repoPaths(m[1])})
		} else if m := haproxyLine.FindStringSubmatch(line); m != nil {
			n, _ := strconv.Atoi(m[2])
			findings = append(findings, Finding{File: strings.TrimPrefix(m[1], repoDir+"/"), Line: n, Message: repoPaths(m[3])})
		}
	}
	lower := strings.ToLower(out)
	// 125 to 128 and signals mean the validator never ran to an answer.
	cause := code >= 125
	for _, c := range sandboxCauses {
		cause = cause || strings.Contains(lower, c)
	}
	if cause {
		why := "the check needs something the sandbox does not have (a host name, a file or more resources)"
		if strings.Contains(out, `open() "`+repoDir+"/") {
			why = "a file the configuration includes is not in the checked folder"
		}
		res := couldNot(image, why, repoPaths(out))
		res.Findings = append(res.Findings, findings...)
		return res
	}
	if len(findings) == 0 {
		findings = []Finding{{Message: "the validator rejected the configuration, see the output"}}
	}
	return CheckResult{Verdict: VerdictFailed, Findings: findings, Output: repoPaths(out), Image: image}
}

type checkPlan struct {
	main    []string
	command string
	hosts   []string
	extra   []File
	rewrite func([]byte) []byte
}

var (
	nginxUpstream   = regexp.MustCompile(`(?m)\b(?:proxy|fastcgi|grpc|uwsgi)_pass\s+(?:[a-z]+://)?([A-Za-z][A-Za-z0-9_.-]*)`)
	nginxServer     = regexp.MustCompile(`(?m)^\s*server\s+([A-Za-z][A-Za-z0-9_.-]*)(?::\d+)?[^{;]*;`)
	nginxCert       = regexp.MustCompile(`(?m)^(\s*ssl_(?:certificate|trusted_certificate|client_certificate)\s+)[^;]+;`)
	nginxKey        = regexp.MustCompile(`(?m)^(\s*ssl_certificate_key\s+)[^;]+;`)
	haproxyServer   = regexp.MustCompile(`(?m)^\s*server\s+\S+\s+([A-Za-z][A-Za-z0-9_.-]*)(?::\d+)?`)
	haproxyCert     = regexp.MustCompile(`(\bcrt\s+)\S+`)
	haproxyCA       = regexp.MustCompile(`(\bca-file\s+)\S+`)
	includableName  = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
	maxStandInHosts = 50
)

func planCheck(engine Engine, files []File) (checkPlan, bool) {
	ext := ".conf"
	if engine == EngineHAProxy {
		ext = ".cfg"
	}
	var main []string
	hostSet := map[string]bool{}
	for _, f := range files {
		// Only plain names reach a command line or an include directive.
		if path.Ext(f.Name) == ext && !strings.Contains(f.Name, "/") && includableName.MatchString(f.Name) {
			main = append(main, f.Name)
		}
		patterns := []*regexp.Regexp{nginxUpstream, nginxServer}
		if engine == EngineHAProxy {
			patterns = []*regexp.Regexp{haproxyServer}
		}
		for _, p := range patterns {
			for _, m := range p.FindAllSubmatch(f.Body, -1) {
				if h := string(m[1]); h != "localhost" && len(hostSet) < maxStandInHosts {
					hostSet[h] = true
				}
			}
		}
	}
	if len(main) == 0 {
		return checkPlan{}, false
	}
	plan := checkPlan{main: main}
	for h := range hostSet {
		plan.hosts = append(plan.hosts, h)
	}
	sort.Strings(plan.hosts)
	if engine == EngineHAProxy {
		plan.command = "haproxy -c"
		for _, n := range main {
			plan.command += " -f " + repoDir + "/" + n
		}
		plan.rewrite = func(b []byte) []byte {
			b = haproxyCert.ReplaceAll(b, []byte("${1}/tmp/lr/combined.pem"))
			return haproxyCA.ReplaceAll(b, []byte("${1}/tmp/lr/cert.pem"))
		}
		return plan, true
	}
	plan.rewrite = func(b []byte) []byte {
		b = nginxKey.ReplaceAll(b, []byte("${1}/tmp/lr/key.pem;"))
		return nginxCert.ReplaceAll(b, []byte("${1}/tmp/lr/cert.pem;"))
	}
	conf := repoDir + "/nginx.conf"
	hasMain := false
	for _, n := range main {
		hasMain = hasMain || n == "nginx.conf"
	}
	if !hasMain {
		var w strings.Builder
		w.WriteString("pid /tmp/nginx.pid;\nevents {}\nhttp {\n  include /etc/nginx/mime.types;\n")
		for _, n := range main {
			w.WriteString("  include " + repoDir + "/" + n + ";\n")
		}
		w.WriteString("}\n")
		plan.extra = append(plan.extra, File{Name: "lr/wrapper.conf", Body: []byte(w.String())})
		conf = "/tmp/lr/wrapper.conf"
	}
	plan.command = "nginx -t -e stderr -p " + repoDir + "/ -c " + conf
	return plan, true
}

// throwawayCert is a self signed pair made for one check, so a configuration
// can be parsed without the real certificates ever being read.
func throwawayCert() (cert, key []byte, err error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "check.invalid"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return nil, nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), nil
}

func buildArchive(files []File, plan checkPlan) (io.Reader, error) {
	cert, key, err := throwawayCert()
	if err != nil {
		return nil, fmt.Errorf("throwaway certificate: %w", err)
	}
	all := make([]File, 0, len(files)+len(plan.extra)+3)
	for _, f := range files {
		all = append(all, File{Name: "repo/" + f.Name, Body: plan.rewrite(f.Body)})
	}
	all = append(all, plan.extra...)
	all = append(all, File{Name: "lr/cert.pem", Body: cert}, File{Name: "lr/key.pem", Body: key},
		File{Name: "lr/combined.pem", Body: append(append([]byte{}, cert...), key...)})
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, f := range all {
		if err := tw.WriteHeader(&tar.Header{Name: f.Name, Mode: 0o644, Size: int64(len(f.Body)), Typeflag: tar.TypeReg}); err != nil {
			return nil, err
		}
		if _, err := tw.Write(f.Body); err != nil {
			return nil, err
		}
	}
	return &buf, tw.Close()
}

var yamlLine = regexp.MustCompile(`line (\d+): (.*)`)

// checkTraefik parses the files. Traefik has no validate command, so a file
// that parses is still not a pass.
func checkTraefik(files []File) CheckResult {
	var findings []Finding
	parsed := 0
	for _, f := range files {
		if e := path.Ext(f.Name); e != ".yml" && e != ".yaml" {
			continue
		}
		parsed++
		dec := yaml.NewDecoder(bytes.NewReader(f.Body))
		for {
			var doc any
			err := dec.Decode(&doc)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				fnd := Finding{File: f.Name, Message: "not valid YAML"}
				if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
					fnd.Line, _ = strconv.Atoi(m[1])
					fnd.Message = m[2]
				}
				findings = append(findings, fnd)
				break
			}
		}
	}
	if len(findings) > 0 {
		return CheckResult{Verdict: VerdictFailed, Findings: findings}
	}
	msg := "Traefik has no validate command, so this configuration cannot be checked here"
	if parsed > 0 {
		msg = "the YAML parses, but Traefik has no validate command, so its meaning cannot be checked here"
	}
	return couldNot("", msg, "")
}
