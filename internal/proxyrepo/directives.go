package proxyrepo

import (
	"path"
	"slices"
	"strings"
)

// Files every stock nginx image ships, so including them says nothing about the host.
var imageFiles = []string{
	"/etc/nginx/mime.types", "/etc/nginx/fastcgi_params", "/etc/nginx/fastcgi.conf",
	"/etc/nginx/scgi_params", "/etc/nginx/uwsgi_params",
}

// uncheckable lists the directives that make the validator's answer worthless:
// they run code during the check, or read files that are not in the repository.
// It reads the files as the validator gets them, after the plan's rewrites.
func uncheckable(engine Engine, files []File, plan checkPlan) []Finding {
	// ref: 0a485e32dfb6
	var found []Finding
	for _, f := range files {
		add := func(line int, msg string) {
			found = append(found, Finding{File: f.Name, Line: line, Message: strings.ToValidUTF8(msg, "?")})
		}
		if engine == EngineNginx {
			eachNginxDirective(plan.rewrite(f.Body), func(words []string, line int) {
				if nginxRunsCode(words[0]) {
					add(line, words[0]+" runs code, so it cannot be checked here")
				}
				if words[0] == "include" && len(words) > 1 && leavesFolder(words[1]) {
					add(line, "include "+words[1]+" points outside the checked folder")
				}
			})
			continue
		}
		if !slices.Contains(plan.main, f.Name) {
			continue
		}
		for i, line := range strings.Split(string(plan.rewrite(f.Body)), "\n") {
			if word := haproxyCode(line); word != "" {
				add(i+1, word+" runs code, so it cannot be checked here")
			}
		}
	}
	return found
}

func nginxRunsCode(name string) bool {
	if name == "load_module" || name == "perl" || strings.Contains(name, "_by_lua") {
		return true
	}
	for _, p := range []string{"js_", "perl_", "lua_"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// leavesFolder reports whether an include can read something other than the
// checked files. A pattern such as ".*" also matches the parent folder.
func leavesFolder(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if strings.HasPrefix(seg, ".") && strings.ContainsAny(seg, "*?[") {
			return true
		}
	}
	clean := path.Clean(p)
	if path.IsAbs(p) {
		return !strings.HasPrefix(clean, repoDir+"/") && !slices.Contains(imageFiles, clean)
	}
	return clean == ".." || strings.HasPrefix(clean, "../")
}

// haproxyCode returns the keyword of a line that loads code. A keyword built
// from a variable or an escape is unknown until HAProxy reads it, so it counts.
func haproxyCode(line string) string {
	words := strings.Fields(strings.NewReplacer(`"`, "", "'", "").Replace(line))
	if len(words) == 0 || strings.HasPrefix(words[0], "#") {
		return ""
	}
	if strings.ContainsAny(words[0], `$\`) {
		return words[0]
	}
	for _, w := range words[:min(2, len(words))] {
		switch w {
		case "lua-load", "lua-load-per-thread", "lua-prepend-path":
			return w
		}
	}
	return ""
}

// eachNginxDirective calls visit with the words of each directive and the line
// it starts on. Words are split and unescaped the way nginx reads them.
func eachNginxDirective(body []byte, visit func(words []string, line int)) {
	var words []string
	line, start := 1, 1
	for i := 0; i < len(body); {
		switch ch := body[i]; ch {
		case '\n', ' ', '\t', '\r':
			if ch == '\n' {
				line++
			}
			i++
		case '#':
			for i < len(body) && body[i] != '\n' {
				i++
			}
		case ';', '{', '}':
			if ch != '}' && len(words) > 0 {
				visit(words, start)
			}
			words = nil
			i++
		default:
			if len(words) == 0 {
				start = line
			}
			word, next := nginxWord(body, i)
			line += strings.Count(string(body[i:next]), "\n")
			words, i = append(words, word), next
		}
	}
}

// nginxWord reads the word starting at i and returns it with the index after it.
func nginxWord(body []byte, i int) (string, int) {
	var quote byte
	if body[i] == '"' || body[i] == '\'' {
		quote = body[i]
		i++
	}
	var w strings.Builder
	for variable := false; i < len(body); i++ {
		ch := body[i]
		if ch == '\\' && i+1 < len(body) {
			i++
			variable = false
			switch next := body[i]; next {
			case '"', '\'', '\\':
				w.WriteByte(next)
			case 't':
				w.WriteByte('\t')
			case 'r':
				w.WriteByte('\r')
			case 'n':
				w.WriteByte('\n')
			default:
				w.WriteByte(ch)
				w.WriteByte(next)
			}
			continue
		}
		if quote != 0 {
			if ch == quote {
				return w.String(), i + 1
			}
		} else if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == ';' || (ch == '{' && !variable) {
			return w.String(), i
		}
		variable = ch == '$' || (ch == '{' && variable)
		w.WriteByte(ch)
	}
	return w.String(), i
}
