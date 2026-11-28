package addons

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"gopkg.in/yaml.v3"
)

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

// deniedMarkup is a deliberately simple, case-insensitive substring rule for
// markdown files and language or docs JSON strings: no raw script, svg or javascript: URL.
var deniedMarkup = []string{"<script", "javascript:", "<svg"}

func contentErr(p, why string) error { return fmt.Errorf("%w: %s %s", ErrContent, p, why) }

func checkContent(kind, p string, data []byte, isTokens bool) error {
	switch strings.ToLower(path.Ext(p)) {
	case ".png":
		if !bytes.HasPrefix(data, pngMagic) {
			return contentErr(p, "is not a PNG image")
		}
	case ".webp":
		if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
			return contentErr(p, "is not a WEBP image")
		}
	case ".md":
		return checkMarkup(p, string(data))
	case ".yml", ".yaml":
		if kind == KindTemplatePack {
			return checkTemplateYAML(p, data)
		}
	case ".json":
		return checkJSON(kind, p, data, isTokens)
	}
	return nil
}

func checkMarkup(p, s string) error {
	low := strings.ToLower(s)
	for _, d := range deniedMarkup {
		if strings.Contains(low, d) {
			return contentErr(p, "contains raw HTML or script markup")
		}
	}
	return nil
}

func checkJSON(kind, p string, data []byte, isTokens bool) error {
	var v any
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&v); err != nil {
		return contentErr(p, "is not valid JSON")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return contentErr(p, "has data after the first JSON value")
	}
	obj, isObj := v.(map[string]any)
	if !isObj && (kind == KindLanguage || isTokens) {
		return contentErr(p, "must be a JSON object")
	}
	if isTokens {
		return checkTokens(p, obj)
	}
	if kind == KindLanguage || kind == KindDocs {
		return checkStrings(p, v)
	}
	return nil
}

func checkStrings(p string, v any) error {
	switch t := v.(type) {
	case string:
		return checkMarkup(p, t)
	case []any:
		for _, x := range t {
			if err := checkStrings(p, x); err != nil {
				return err
			}
		}
	case map[string]any:
		for _, x := range t {
			if err := checkStrings(p, x); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkTokens allows only color and length values so a theme cannot smuggle
// url(), @import or a CSS injection through a variable.
func checkTokens(p string, obj map[string]any) error {
	if len(obj) == 0 || len(obj) > 512 {
		return fmt.Errorf("%w: %s must hold 1 to 512 tokens", ErrContent, p)
	}
	for k, raw := range obj {
		val, ok := raw.(string)
		if !tokenName.MatchString(k) || !ok || (!tokenColor.MatchString(val) && !tokenLength.MatchString(val)) {
			return fmt.Errorf("%w: %s token %q is not a plain color or length", ErrContent, p, k)
		}
	}
	return nil
}

// checkTemplateYAML refuses compose-style settings that give a template the host:
// privileged mode, host namespaces, host devices and bind mounts.
func checkTemplateYAML(p string, data []byte) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	for {
		var doc any
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return contentErr(p, "is not valid YAML")
		}
		if why := privilegedWhy(doc); why != "" {
			return contentErr(p, "asks for "+why)
		}
	}
}

func isTrue(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return strings.EqualFold(t, "true")
	}
	return false
}

func privilegedWhy(v any) string {
	switch t := v.(type) {
	case []any:
		for _, x := range t {
			if w := privilegedWhy(x); w != "" {
				return w
			}
		}
	case map[string]any:
		for k, x := range t {
			if w := keyWhy(k, x); w != "" {
				return w
			}
			if w := privilegedWhy(x); w != "" {
				return w
			}
		}
	}
	return ""
}

func keyWhy(k string, x any) string {
	switch k {
	case "privileged":
		if isTrue(x) {
			return "privileged mode"
		}
	case "network_mode", "pid", "ipc", "userns_mode", "uts":
		if s, ok := x.(string); ok && strings.EqualFold(s, "host") {
			return "the host " + k
		}
	case "devices":
		if l, ok := x.([]any); ok && len(l) > 0 {
			return "host devices"
		}
	case "cap_add":
		if l, ok := x.([]any); ok {
			for _, c := range l {
				if s, _ := c.(string); strings.EqualFold(s, "SYS_ADMIN") || strings.EqualFold(s, "ALL") {
					return "a broad capability"
				}
			}
		}
	case "volumes":
		if l, ok := x.([]any); ok {
			for _, e := range l {
				if bindMount(e) {
					return "a host mount"
				}
			}
		}
	}
	return ""
}

func bindMount(e any) bool {
	switch t := e.(type) {
	case string:
		src, _, _ := strings.Cut(t, ":")
		return strings.HasPrefix(src, "/") || strings.HasPrefix(src, ".") || strings.HasPrefix(src, "~") || strings.HasPrefix(src, "$")
	case map[string]any:
		return t["type"] == "bind"
	}
	return false
}
