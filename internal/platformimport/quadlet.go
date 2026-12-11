package platformimport

import (
	"fmt"
	"strconv"
	"strings"
)

// QuadletUnit is one Podman Quadlet .container file or a systemd .service
// unit that wraps podman run or docker run, reduced to the keys that map.
type QuadletUnit struct {
	Name string
	Data []byte
}

// ParseQuadletUnits converts units into an app each. Values of Environment
// and Secret keys are never read, only their names.
func ParseQuadletUnits(units []QuadletUnit, source string) (EmitInput, error) {
	// ref: 82191ee81917
	in := EmitInput{Source: source}
	for _, u := range units {
		app, err := quadletApp(u)
		if err != nil {
			in.Notes = append(in.Notes, fmt.Sprintf("%s skipped: %v", u.Name, err))
			continue
		}
		in.Apps = append(in.Apps, app)
	}
	if len(in.Apps) == 0 {
		return in, fmt.Errorf("no container unit to emit:\n  %s", strings.Join(in.Notes, "\n  "))
	}
	return in, nil
}

// iniSections reads systemd style INI: repeated keys stay in order.
func iniSections(data []byte) map[string]map[string][]string {
	out := map[string]map[string][]string{}
	cur := ""
	var pending string
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if pending != "" {
			line = pending + " " + line
			pending = ""
		}
		if strings.HasSuffix(line, "\\") {
			pending = strings.TrimSpace(strings.TrimSuffix(line, "\\"))
			continue
		}
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' && line[len(line)-1] == ']' {
			cur = line[1 : len(line)-1]
			if out[cur] == nil {
				out[cur] = map[string][]string{}
			}
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || cur == "" {
			continue
		}
		k = strings.TrimSpace(k)
		out[cur][k] = append(out[cur][k], strings.TrimSpace(v))
	}
	return out
}

func quadletApp(u QuadletUnit) (EmitApp, error) {
	name := u.Name
	for _, ext := range []string{".container", ".service"} {
		name = strings.TrimSuffix(name, ext)
	}
	app := EmitApp{Name: SanitizeName(name), PortlessOK: true}
	secs := iniSections(u.Data)
	if strings.HasSuffix(u.Name, ".service") {
		return serviceUnitApp(app, secs)
	}
	c := secs["Container"]
	if c == nil {
		return app, fmt.Errorf("no [Container] section")
	}
	first := func(k string) string {
		if v := c[k]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	app.Image = first("Image")
	if app.Image == "" || strings.HasSuffix(app.Image, ".build") || strings.HasSuffix(app.Image, ".image") {
		return app, fmt.Errorf("the image is empty or a Quadlet reference: build and push an image, then add an App")
	}
	if n := first("ContainerName"); n != "" {
		app.Name = SanitizeName(n)
	}
	for _, p := range c["PublishPort"] {
		if port := publishContainerPort(p); port > 0 && app.Port == 0 {
			app.Port = port
		} else if port > 0 {
			app.Notes = append(app.Notes, "extra published port "+strconv.Itoa(port)+" has no App field, add it by hand")
		}
	}
	for _, e := range c["Environment"] {
		if k, _, ok := strings.Cut(e, "="); ok {
			app.Secrets = append(app.Secrets, EmitSecret{Name: strings.TrimSpace(k), Hint: "Environment of unit " + u.Name + ", value not read"})
		}
	}
	for _, e := range c["Secret"] {
		n, _, _ := strings.Cut(e, ",")
		app.Secrets = append(app.Secrets, EmitSecret{Name: SanitizeName(n), Hint: "podman secret of unit " + u.Name + ", value not read"})
	}
	if ex := first("Exec"); ex != "" {
		app.Command = strings.Fields(ex)
	}
	if hc := first("HealthCmd"); hc != "" {
		argv, note := quadletHealthExec(hc)
		app.HealthExec = argv
		if note != "" {
			app.Notes = append(app.Notes, note)
		}
	}
	if m := first("Memory"); m != "" {
		app.Memory = m
	}
	for _, v := range c["Volume"] {
		app.Notes = append(app.Notes, "volume "+volumeTarget(v)+" needs a volume or bind mount in the target")
	}
	for _, k := range []string{"Network", "AddCapability", "PodmanArgs", "User", "Pod", "AutoUpdate"} {
		if first(k) != "" {
			app.Notes = append(app.Notes, k+" has no App field, review it by hand")
		}
	}
	return app, nil
}

// serviceUnitApp reads ExecStart of a plain unit that runs podman or docker.
func serviceUnitApp(app EmitApp, secs map[string]map[string][]string) (EmitApp, error) {
	starts := secs["Service"]["ExecStart"]
	if len(starts) == 0 {
		return app, fmt.Errorf("no ExecStart")
	}
	fields := strings.Fields(strings.TrimLeft(starts[0], "-@+!"))
	if len(fields) < 3 || (!strings.HasSuffix(fields[0], "podman") && !strings.HasSuffix(fields[0], "docker")) || fields[1] != "run" {
		return app, fmt.Errorf("ExecStart is not a podman run or docker run command")
	}
	args := fields[2:]
	for i := 0; i < len(args); i++ {
		a := args[i]
		next := func() string {
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch {
		case a == "-p" || a == "--publish":
			if p := publishContainerPort(next()); p > 0 && app.Port == 0 {
				app.Port = p
			}
		case a == "-e" || a == "--env":
			if k, _, ok := strings.Cut(next(), "="); ok {
				app.Secrets = append(app.Secrets, EmitSecret{Name: k, Hint: "env of ExecStart, value not read"})
			}
		case a == "--name":
			app.Name = SanitizeName(next())
		case a == "-v" || a == "--volume":
			app.Notes = append(app.Notes, "volume "+volumeTarget(next())+" needs a volume or bind mount in the target")
		case strings.HasPrefix(a, "-"):
			if !strings.Contains(a, "=") && (a == "--network" || a == "--restart" || a == "--user" || a == "--memory" || a == "-m") {
				next()
			}
		default:
			app.Image = a
			if i+1 < len(args) {
				app.Command = args[i+1:]
			}
			return app, nil
		}
	}
	return app, fmt.Errorf("ExecStart names no image")
}

// publishContainerPort returns the container side of HOST:CONTAINER[/proto].
func publishContainerPort(p string) int {
	p, _, _ = strings.Cut(p, "/")
	parts := strings.Split(p, ":")
	n, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil {
		return 0
	}
	return n
}

func volumeTarget(v string) string {
	parts := strings.Split(v, ":")
	if len(parts) >= 2 {
		return parts[1]
	}
	return parts[0]
}

// quadletHealthExec maps a podman HealthCmd to an argv the exec probe runs
// directly. Shell forms become one sh -c string so operators like || survive.
func quadletHealthExec(hc string) ([]string, string) {
	hc = strings.TrimSpace(hc)
	head, rest, _ := strings.Cut(hc, " ")
	rest = strings.TrimSpace(rest)
	switch head {
	case "NONE":
		return nil, ""
	case "CMD-SHELL":
		hc = rest
	case "CMD":
		if rest != "" && !strings.ContainsAny(rest, "|&;<>$`'\"()") {
			return strings.Fields(rest), ""
		}
		hc = rest
	}
	if hc == "" || len(hc) > 4096 {
		return nil, "HealthCmd could not be mapped to an exec probe, add the health check by hand"
	}
	return []string{"/bin/sh", "-c", hc}, ""
}
