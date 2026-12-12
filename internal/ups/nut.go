// Package ups reads a UPS from a NUT server and stops and restarts workloads around power loss.
package ups

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

const (
	maxNUTLine = 4096
	maxNUTVars = 512
)

// Target is the NUT server and UPS to read. Password is never logged.
type Target struct {
	Address  string
	UPS      string
	Username string
	Password string
	Timeout  time.Duration
}

// Reading is one fresh answer from the NUT server.
type Reading struct {
	Status    string
	Online    bool
	OnBattery bool
	Low       bool
	// ChargePercent and Runtime are nil when the driver does not report them.
	ChargePercent *int
	Runtime       *time.Duration
	Model         string
}

// Read fetches the UPS variables with upsd's LIST VAR.
func Read(ctx context.Context, t Target) (Reading, error) {
	// ref: cedf219333d3
	if !safeWord(t.UPS) {
		return Reading{}, errors.New("ups: invalid UPS name")
	}
	ctx, cancel := context.WithTimeout(ctx, t.Timeout)
	defer cancel()
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", t.Address)
	if err != nil {
		return Reading{}, fmt.Errorf("ups: connect: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return Reading{}, fmt.Errorf("ups: set deadline: %w", err)
		}
	}
	r := bufio.NewReaderSize(conn, maxNUTLine)
	if t.Username != "" {
		if err := command(conn, r, "USERNAME", t.Username); err != nil {
			return Reading{}, err
		}
		if err := command(conn, r, "PASSWORD", t.Password); err != nil {
			return Reading{}, err
		}
	}
	vars, err := listVars(conn, r, t.UPS)
	if err != nil {
		return Reading{}, err
	}
	_, _ = io.WriteString(conn, "LOGOUT\n")
	return parseReading(vars)
}

// safeWord refuses anything that could add a second protocol command.
func safeWord(s string) bool {
	return s != "" && !strings.ContainsAny(s, " \t\r\n\"\\")
}

func command(w io.Writer, r *bufio.Reader, verb, arg string) error {
	if strings.ContainsAny(arg, "\r\n") {
		return fmt.Errorf("ups: %s contains a line break", verb)
	}
	quoted := `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(arg) + `"`
	if _, err := io.WriteString(w, verb+" "+quoted+"\n"); err != nil {
		return fmt.Errorf("ups: send %s: %w", verb, err)
	}
	line, err := readLine(r)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(line, "OK") {
		return fmt.Errorf("ups: %s refused: %s", verb, line)
	}
	return nil
}

func readLine(r *bufio.Reader) (string, error) {
	line, err := r.ReadSlice('\n')
	if err != nil {
		return "", fmt.Errorf("ups: read: %w", err)
	}
	return strings.TrimRight(string(line), "\r\n"), nil
}

func listVars(w io.Writer, r *bufio.Reader, name string) (map[string]string, error) {
	if _, err := io.WriteString(w, "LIST VAR "+name+"\n"); err != nil {
		return nil, fmt.Errorf("ups: send list: %w", err)
	}
	line, err := readLine(r)
	if err != nil {
		return nil, err
	}
	if line != "BEGIN LIST VAR "+name {
		return nil, fmt.Errorf("ups: server answered %q", line)
	}
	vars := map[string]string{}
	prefix := "VAR " + name + " "
	for len(vars) <= maxNUTVars {
		line, err := readLine(r)
		if err != nil {
			return nil, err
		}
		if line == "END LIST VAR "+name {
			return vars, nil
		}
		rest, ok := strings.CutPrefix(line, prefix)
		if !ok {
			return nil, fmt.Errorf("ups: unexpected line %q", line)
		}
		key, value, ok := strings.Cut(rest, " ")
		if !ok {
			return nil, fmt.Errorf("ups: unexpected line %q", line)
		}
		value = strings.TrimSuffix(strings.TrimPrefix(value, `"`), `"`)
		vars[key] = strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(value)
	}
	return nil, errors.New("ups: too many variables")
}

func parseReading(vars map[string]string) (Reading, error) {
	out := Reading{Status: vars["ups.status"], Model: vars["ups.model"]}
	for _, flag := range strings.Fields(out.Status) {
		switch flag {
		case "OL":
			out.Online = true
		case "OB":
			out.OnBattery = true
		case "LB":
			out.Low = true
		}
	}
	// Neither on line nor on battery means the server knows nothing useful.
	if !out.Online && !out.OnBattery {
		return Reading{}, fmt.Errorf("ups: no line or battery state in status %q", out.Status)
	}
	if v, err := strconv.ParseFloat(vars["battery.charge"], 64); err == nil && v >= 0 && v <= 100 {
		pct := int(v)
		out.ChargePercent = &pct
	}
	if v, err := strconv.ParseFloat(vars["battery.runtime"], 64); err == nil && v >= 0 {
		d := time.Duration(v) * time.Second
		out.Runtime = &d
	}
	return out, nil
}
