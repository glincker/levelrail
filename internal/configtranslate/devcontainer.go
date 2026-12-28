package configtranslate

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/platformimport"
)

// FormatDevcontainer is a repository's devcontainer.json.
const FormatDevcontainer Format = "devcontainer"

// DevcontainerFiles are the two places a repository keeps its dev container config.
var DevcontainerFiles = []string{".devcontainer/devcontainer.json", ".devcontainer.json"}

type devcontainerJSON struct {
	Image string `json:"image"`
	Build *struct {
		Dockerfile string `json:"dockerfile"`
	} `json:"build"`
	DockerComposeFile json.RawMessage            `json:"dockerComposeFile"`
	Features          map[string]json.RawMessage `json:"features"`
	ForwardPorts      []json.RawMessage          `json:"forwardPorts"`
	AppPort           json.RawMessage            `json:"appPort"`
	ContainerEnv      map[string]string          `json:"containerEnv"`
	PostCreateCommand json.RawMessage            `json:"postCreateCommand"`
}

// devcontainerDatabases maps a feature name to the database engine the app likely needs.
var devcontainerDatabases = map[string]string{"postgres": "postgres", "postgresql": "postgres", "mysql": "mysql", "redis": "redis", "redis-server": "redis", "mongodb": "mongodb"}

func devcontainerFile(files map[string][]byte) (string, []byte, bool) {
	// ref: f113fbe3eed9
	for _, name := range DevcontainerFiles {
		if b, ok := lookup(files, name); ok {
			return name, b, true
		}
	}
	return "", nil, false
}

// translateDevcontainer proposes runtime hints. A dev container describes a
// workspace, so its image and setup command are findings, never runtime values.
func translateDevcontainer(files map[string][]byte, o options) (Fragment, []Finding) {
	frag := Fragment{Version: 1, Services: map[string]Service{}}
	name, raw, ok := devcontainerFile(files)
	if !ok {
		return frag, nil
	}
	var dc devcontainerJSON
	if err := json.Unmarshal(stripJSONC(raw), &dc); err != nil {
		return frag, []Finding{{Code: "devcontainer.invalid", Severity: SeverityWarn, Source: name,
			Message: "devcontainer.json is not valid: " + err.Error(), Fix: "Fix the syntax and run the translation again."}}
	}
	var fs []Finding
	add := func(code string, sev Severity, subject, msg, fix string) {
		fs = append(fs, Finding{Code: code, Severity: sev, Source: name, Subject: subject, Message: msg, Fix: fix})
	}
	svc := Service{Build: Build{Type: "railpack"}, Port: o.nodePort}
	if dc.Build != nil && dc.Build.Dockerfile != "" {
		add("devcontainer.build.dockerfile", SeverityInfo, dc.Build.Dockerfile,
			"the dev container builds its own Dockerfile, which is a development image", "Use it for the app only if it also runs the app.")
	}
	if dc.Image != "" {
		add("devcontainer.image", SeverityInfo, dc.Image, "dev container image "+dc.Image+" names the language toolchain",
			"Match the runtime version in the build settings; the dev image itself is not deployed.")
	}
	if len(dc.DockerComposeFile) > 0 {
		add("devcontainer.compose", SeverityWarn, "dockerComposeFile", "the dev container runs a compose file",
			"Import that compose file to create its services.")
	}
	ports := devcontainerPorts(dc)
	if len(ports) > 0 {
		svc.Port = ports[0]
		if len(ports) > 1 {
			add("devcontainer.ports", SeverityInfo, "forwardPorts", fmt.Sprintf("%d ports are forwarded, %d is proposed as the app port", len(ports), ports[0]),
				"Change the port if another one serves the app.")
		}
	}
	for _, id := range sortedKeys(dc.Features) {
		short := id[strings.LastIndex(id, "/")+1:]
		short, _, _ = strings.Cut(short, ":")
		if engine := devcontainerDatabases[short]; engine != "" {
			if frag.Databases == nil {
				frag.Databases = map[string]Database{}
			}
			frag.Databases[engine] = Database{Engine: engine}
			continue
		}
		add("devcontainer.feature", SeverityInfo, short, "feature "+id+" adds a tool to the dev container",
			"If the app needs it at run time, add it to the Dockerfile or build settings.")
	}
	for _, k := range sortedKeys(dc.ContainerEnv) {
		if svc.Env == nil {
			svc.Env = map[string]Env{}
		}
		v := dc.ContainerEnv[k]
		if platformimport.LooksSecret(k) || platformimport.ValueLooksSecret(v) || strings.Contains(v, "${") {
			svc.Env[k] = Env{Secret: true, Required: true}
			continue
		}
		svc.Env[k] = Env{Value: v}
	}
	if cmd := devcontainerCommand(dc.PostCreateCommand); cmd != "" {
		add("devcontainer.postcreate", SeverityInfo, "postCreateCommand", "setup command: "+cmd,
			"It prepares a workspace. Use it as a build or pre-deploy step only if the app needs it.")
	}
	frag.Services["web"] = svc
	return frag, fs
}

func devcontainerPorts(dc devcontainerJSON) []int {
	raws := append([]json.RawMessage{}, dc.ForwardPorts...)
	var many []json.RawMessage
	if json.Unmarshal(dc.AppPort, &many) == nil {
		raws = append(many, raws...)
	} else if len(dc.AppPort) > 0 {
		raws = append([]json.RawMessage{dc.AppPort}, raws...)
	}
	var out []int
	for _, r := range raws {
		var n int
		if json.Unmarshal(r, &n) != nil {
			var s string
			if json.Unmarshal(r, &s) != nil {
				continue
			}
			// "host:container" keeps the container side.
			if _, err := fmt.Sscanf(s[strings.LastIndex(s, ":")+1:], "%d", &n); err != nil {
				continue
			}
		}
		if n > 0 && n < 65536 {
			out = append(out, n)
		}
	}
	return out
}

func devcontainerCommand(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		return strings.Join(list, " ")
	}
	var named map[string]json.RawMessage
	if json.Unmarshal(raw, &named) != nil {
		return ""
	}
	var parts []string
	for _, k := range sortedKeys(named) {
		if c := devcontainerCommand(named[k]); c != "" {
			parts = append(parts, c)
		}
	}
	return strings.Join(parts, "; ")
}

// stripJSONC removes comments and trailing commas, which devcontainer.json allows.
func stripJSONC(in []byte) []byte {
	out := make([]byte, 0, len(in))
	inString := false
	for i := 0; i < len(in); i++ {
		c := in[i]
		switch {
		case inString:
			out = append(out, c)
			if c == '\\' && i+1 < len(in) {
				i++
				out = append(out, in[i])
			} else if c == '"' {
				inString = false
			}
		case c == '"':
			inString = true
			out = append(out, c)
		case c == '/' && i+1 < len(in) && in[i+1] == '/':
			for i < len(in) && in[i] != '\n' {
				i++
			}
			out = append(out, '\n')
		case c == '/' && i+1 < len(in) && in[i+1] == '*':
			i += 2
			for i+1 < len(in) && (in[i] != '*' || in[i+1] != '/') {
				i++
			}
			i++
		case c == '}' || c == ']':
			j := len(out) - 1
			for j >= 0 && (out[j] == ' ' || out[j] == '\n' || out[j] == '\r' || out[j] == '\t') {
				j--
			}
			if j >= 0 && out[j] == ',' {
				out[j] = ' '
			}
			out = append(out, c)
		default:
			out = append(out, c)
		}
	}
	return out
}
