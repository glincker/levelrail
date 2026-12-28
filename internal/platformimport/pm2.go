package platformimport

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Runtimes a host process can be recognized as.
const (
	RuntimeNode   = "node"
	RuntimePython = "python"
	RuntimeBinary = "binary"
)

// HostProcess is a long running app found outside containers. Env values are never kept.
type HostProcess struct {
	Name     string   `json:"name"`
	Manager  string   `json:"manager"`
	Runtime  string   `json:"runtime"`
	Command  string   `json:"command"`
	WorkDir  string   `json:"work_dir,omitempty"`
	Port     int      `json:"port,omitempty"`
	EnvNames []string `json:"env_names,omitempty"`
	pid      int
}

var (
	secretFlagRe = regexp.MustCompile(`(?i)((?:pass(?:word)?|secret|token|api[-_]?key|auth)[a-z0-9_-]*(?:=| +))("[^"]*"|'[^']*'|\S+)`)
	urlCredRe    = regexp.MustCompile(`([a-z][a-z0-9+.-]*://)[^/\s@]+@`)
)

// maskCommand hides values that look like credentials in a start command.
func maskCommand(s string) string {
	// ref: 71cce02b1fce
	s = urlCredRe.ReplaceAllString(s, "${1}***@")
	return secretFlagRe.ReplaceAllString(s, "${1}***")
}

func runtimeOf(command string) string {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return RuntimeBinary
	}
	exe := path.Base(fields[0])
	switch {
	case exe == "node" || exe == "nodejs" || exe == "npm" || exe == "yarn" || exe == "pnpm" || exe == "bun" || strings.HasSuffix(exe, ".js") || strings.HasSuffix(exe, ".mjs"):
		return RuntimeNode
	case strings.HasPrefix(exe, "python") || exe == "gunicorn" || exe == "uvicorn" || strings.HasSuffix(exe, ".py"):
		return RuntimePython
	default:
		return RuntimeBinary
	}
}

// pm2NoiseEnv are variables pm2 or the login shell add to every process.
var pm2NoiseEnv = []string{"HOME", "PATH", "SHELL", "USER", "LOGNAME", "PWD", "OLDPWD", "LANG", "TERM", "SHLVL", "_", "MAIL", "unique_id"}

// ParsePM2 reads `pm2 jlist` output. Text pm2 prints before the array is skipped.
func ParsePM2(raw []byte) ([]HostProcess, error) {
	start := strings.Index(string(raw), "[{")
	if start < 0 {
		return nil, nil
	}
	var list []struct {
		Name string `json:"name"`
		PID  int    `json:"pid"`
		Env  struct {
			ExecPath    string                     `json:"pm_exec_path"`
			CWD         string                     `json:"pm_cwd"`
			Interpreter string                     `json:"exec_interpreter"`
			Args        json.RawMessage            `json:"args"`
			Env         map[string]json.RawMessage `json:"env"`
		} `json:"pm2_env"`
	}
	if err := json.Unmarshal(raw[start:], &list); err != nil {
		return nil, fmt.Errorf("decode pm2 list: %w", err)
	}
	seen := map[string]bool{}
	var out []HostProcess
	for _, p := range list {
		// Cluster mode lists one entry per instance.
		if seen[p.Name] {
			continue
		}
		seen[p.Name] = true
		parts := []string{p.Env.ExecPath}
		if in := p.Env.Interpreter; in != "" && in != "none" {
			parts = []string{in, p.Env.ExecPath}
		}
		var args []string
		if json.Unmarshal(p.Env.Args, &args) == nil {
			parts = append(parts, args...)
		}
		cmd := strings.Join(parts, " ")
		hp := HostProcess{Name: SanitizeName(p.Name), Manager: "pm2", Runtime: runtimeOf(cmd), Command: maskCommand(cmd), WorkDir: p.Env.CWD, pid: p.PID}
		for k, v := range p.Env.Env {
			if slices.Contains(pm2NoiseEnv, k) || strings.HasPrefix(k, "pm_") || strings.HasPrefix(k, "PM2_") {
				continue
			}
			if k == "PORT" {
				hp.Port = portValue(strings.Trim(string(v), `"`))
			}
			hp.EnvNames = append(hp.EnvNames, k)
		}
		slices.Sort(hp.EnvNames)
		out = append(out, hp)
	}
	return out, nil
}

func portValue(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 65535 {
		return 0
	}
	return n
}
