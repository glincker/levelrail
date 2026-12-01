package spec

import (
	"fmt"
	"sort"
)

// allowedCapAdd is the fixed set an app may add beyond the minimal profile.
var allowedCapAdd = map[string]bool{
	"NET_RAW": true, "SYS_CHROOT": true, "AUDIT_WRITE": true, "MKNOD": true,
	"SETFCAP": true, "SETPCAP": true,
}

// refusedCapAdd are never grantable through runtime, whatever the settings say.
var refusedCapAdd = map[string]bool{
	"SYS_ADMIN": true, "NET_ADMIN": true, "SYS_PTRACE": true, "SYS_MODULE": true,
	"SYS_RAWIO": true, "SYS_BOOT": true, "ALL": true,
}

// CapAddError is a refused cap_add entry; Refused marks the never-allowed list.
type CapAddError struct {
	Cap     string
	Refused bool
	Gated   bool
}

func (e *CapAddError) Error() string {
	switch {
	case e.Gated:
		return "runtime.cap_add: disabled, an operator must enable the runtime.cap_add_enabled setting"
	case e.Refused:
		return fmt.Sprintf("runtime.cap_add: %s is never allowed", e.Cap)
	}
	return fmt.Sprintf("runtime.cap_add: %s is not on the allowed list (%v)", e.Cap, AllowedCapAdd())
}

// AllowedCapAdd lists the capabilities cap_add accepts, sorted.
func AllowedCapAdd() []string {
	out := make([]string, 0, len(allowedCapAdd))
	for c := range allowedCapAdd {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

func (r *RuntimeOptions) validateCapAdd() error {
	if len(r.CapAdd) == 0 {
		return nil
	}
	for _, raw := range r.CapAdd {
		c := NormalizeCap(raw)
		switch {
		case refusedCapAdd[c]:
			return &CapAddError{Cap: c, Refused: true}
		case !allowedCapAdd[c]:
			return &CapAddError{Cap: c}
		}
	}
	if len(r.CapAdd) > len(allowedCapAdd) {
		return fmt.Errorf("runtime.cap_add: too many entries")
	}
	if runtimeLimit(envRuntimeCapAddEnabled, 0) != 1 {
		return &CapAddError{Gated: true}
	}
	return nil
}

func (r *RuntimeOptions) validateNoNewPrivileges() error {
	if r.NoNewPrivileges != nil && !*r.NoNewPrivileges && runtimeLimit(envRuntimeNnpOffEnabled, 0) != 1 {
		return fmt.Errorf("runtime.no_new_privileges: false is disabled, an operator must enable the runtime.no_new_privileges_off_enabled setting")
	}
	return nil
}

// NormalizedCapAdd returns the validated entries upper-cased and deduplicated.
func (r *RuntimeOptions) NormalizedCapAdd() []string {
	if r == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, c := range r.CapAdd {
		if n := NormalizeCap(c); !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}
