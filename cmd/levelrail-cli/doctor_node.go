package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/agent/pinned"
	"github.com/glincker/levelrail/internal/buildernode"
)

const (
	envDoctorNodeTimeout    = "APP_DOCTOR_NODE_TIMEOUT"
	defaultDoctorNodeWait   = 8 * time.Second
	doctorNodeShortPinChars = 12
)

// doctorNodeInput is the agent endpoint to probe and the CA pin to hold it to. An empty CAPin
// means no pin is known, which is reported as a warning and never as a pass.
type doctorNodeInput struct {
	Prog, Addr, CAPin, PinSource string
}

// doctorNodeReport is "doctor node" output: the agent port check, then the pin check.
type doctorNodeReport struct {
	OK     bool                `json:"ok"`
	Addr   string              `json:"agent_addr"`
	Checks []doctorClientCheck `json:"checks"`
}

// runDoctorNodeChecks opens the agent port, then handshakes with the pin enforced exactly as
// builder join does (pinned.EnrollTLSConfig). A pin mismatch is a failure with no override and
// the stored pin is never replaced.
func runDoctorNodeChecks(ctx context.Context, in doctorNodeInput, lookupEnv func(string) (string, bool)) doctorNodeReport {
	rep := doctorNodeReport{Addr: in.Addr}
	timeout := defaultDoctorNodeWait
	if v, ok := lookupEnv(envDoctorNodeTimeout); ok {
		if d, err := time.ParseDuration(strings.TrimSpace(v)); err == nil && d > 0 {
			timeout = d
		}
	}
	port := doctorNodePortCheck(ctx, in, timeout)
	rep.Checks = append(rep.Checks, port)
	rep.Checks = append(rep.Checks, doctorNodePinCheck(ctx, in, timeout, port.Status == doctorFail))
	rep.OK = true
	for _, c := range rep.Checks {
		if c.Status == doctorFail {
			rep.OK = false
		}
	}
	return rep
}

func doctorNodePortCheck(ctx context.Context, in doctorNodeInput, timeout time.Duration) doctorClientCheck {
	c := doctorClientCheck{ID: "agent_port", Name: "Agent port"}
	dctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := time.Now()
	conn, err := (&net.Dialer{}).DialContext(dctx, "tcp", in.Addr)
	if err != nil {
		c.Status, c.Message, c.Why = doctorFail, "could not open "+in.Addr, netFailure(err)
		c.Next = []string{"check the agent port and your firewall, then run " + in.Prog + " doctor node"}
		return c
	}
	_ = conn.Close()
	c.Status, c.Message = doctorOK, in.Addr+" accepts connections"
	c.Detail = fmt.Sprintf("connect %dms", time.Since(start).Milliseconds())
	return c
}

func doctorNodePinCheck(ctx context.Context, in doctorNodeInput, timeout time.Duration, portFailed bool) doctorClientCheck {
	c := doctorClientCheck{ID: "agent_pin", Name: "Agent CA pin"}
	switch {
	case portFailed:
		c.Status, c.Message = doctorSkipped, "skipped because the agent port did not open"
		return c
	case in.CAPin == "":
		c.Status, c.Message = doctorWarn, "no CA pin is stored on this machine, so the agent was not verified"
		c.Why = "without a pin any host on this address could answer as the control plane"
		c.Next = []string{in.Prog + " doctor node --ca-fingerprint <sha256 shown by the control plane>"}
		return c
	}
	dctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	dialer := tls.Dialer{NetDialer: &net.Dialer{Timeout: timeout}, Config: pinned.EnrollTLSConfig(in.CAPin)}
	conn, err := dialer.DialContext(dctx, "tcp", in.Addr)
	if err != nil {
		c.Status = doctorFail
		if errors.Is(err, pinned.ErrMismatch) {
			// Security failure: report only the short pinned id, never offer to trust what was seen.
			c.Message = "the agent port answers with a CA that does not match the pin"
			c.Why = fmt.Sprintf("pinned CA %s (from %s) was not presented, so this may not be your control plane", doctorNodeShortPin(in.CAPin), in.PinSource)
			c.Next = []string{"do not join or trust this address until the owner confirms it", "if the CA was rotated on purpose, rejoin with the new fingerprint: " + in.Prog + " builder join --ca-fingerprint <new>"}
			return c
		}
		c.Message, c.Why = "TLS handshake with the agent port failed", netFailure(err)
		c.Next = []string{"check that this is the control plane agent port, then run " + in.Prog + " doctor node"}
		return c
	}
	_ = conn.Close()
	c.Status, c.Message = doctorOK, "the agent presents the pinned CA "+doctorNodeShortPin(in.CAPin)
	c.Detail = "pin from " + in.PinSource
	return c
}

// normalizeNodePin accepts the sha256: prefix some tools print before the hex.
func normalizeNodePin(fp string) string {
	fp = strings.TrimSpace(fp)
	if len(fp) >= 7 && strings.EqualFold(fp[:7], "sha256:") {
		fp = fp[7:]
	}
	return pinned.Normalize(fp)
}

func doctorNodeShortPin(pin string) string {
	if len(pin) > doctorNodeShortPinChars {
		return pin[:doctorNodeShortPinChars]
	}
	return pin
}

// doctorNodeInputFromFlags uses the joined builder config when there is one, otherwise the server
// host plus the agent port, so a joined machine needs no flags.
func doctorNodeInputFromFlags(prog, addrFlag, pinFlag, apiURL string, lookupEnv func(string) (string, bool)) (doctorNodeInput, error) {
	in := doctorNodeInput{Prog: prog, Addr: addrFlag}
	if pinFlag != "" {
		in.CAPin, in.PinSource = normalizeNodePin(pinFlag), "--ca-fingerprint"
	}
	if dir, err := builderDir(); err == nil {
		if cfg, cerr := buildernode.LoadConfig(dir); cerr == nil {
			if in.Addr == "" {
				in.Addr = cfg.AgentAddr
			}
			if in.CAPin == "" && cfg.CAFingerprint != "" {
				in.CAPin, in.PinSource = normalizeNodePin(cfg.CAFingerprint), "this machine's builder join"
			}
		}
	}
	if in.Addr != "" {
		return in, nil
	}
	u, err := url.Parse(apiURL)
	if err != nil || u.Hostname() == "" {
		return in, errors.New("no agent address: pass --agent-addr host:port or sign in first")
	}
	port := buildernode.DefaultAgentPort
	if v, ok := lookupEnv(buildernode.EnvAgentPort); ok {
		if n, perr := strconv.Atoi(strings.TrimSpace(v)); perr == nil && n > 0 && n < 65536 {
			port = n
		}
	}
	in.Addr = net.JoinHostPort(u.Hostname(), strconv.Itoa(port))
	return in, nil
}

// runDoctorNode is "doctor node": the agent port and CA pin as seen from this machine.
func runDoctorNode(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "doctor node", "print the node checks as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, doctorUsage(prog)) }
	addrFlag := fs.String("agent-addr", "", "control plane agent address host:port (default: the joined builder's, else the server host and the agent port)")
	pinFlag := fs.String("ca-fingerprint", "", "CA SHA-256 fingerprint to hold the agent to (default: the pin from builder join)")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	ci := doctorClientInputFromFlags(prog, tokenFlag, apiURLFlag, profileFlag, lookupEnv)
	in, err := doctorNodeInputFromFlags(prog, *addrFlag, *pinFlag, ci.APIURL, lookupEnv)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("%v", err))
	}
	rep := runDoctorNodeChecks(context.Background(), in, lookupEnv)
	st := errorStyler(stdout, jsonOut)
	if err := renderResult(stdout, of.Format, of.Query, rep, func() {
		printDoctorClientHuman(stdout, st, doctorClientReport{OK: rep.OK, Server: rep.Addr, Checks: rep.Checks})
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if !rep.OK {
		return exitUsage
	}
	return exitOK
}
