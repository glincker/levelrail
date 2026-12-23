package compose

import (
	"fmt"
	"strings"
)

// PromptedArgSecretKey is the sealed per app key for a command placeholder, kept
// apart from env secret names so the two never collide.
func PromptedArgSecretKey(key string) string {
	// ref: 4e9ecad487ee
	return "prompted_arg_" + strings.ToLower(key)
}

// SubstitutePrompted fills saved-template placeholders in one argv entry from
// lookup. The value lands in the container argv, as any command argument does.
func SubstitutePrompted(entry string, lookup func(key string) (string, bool, error)) (string, error) {
	out := entry
	for _, v := range FindMagicVars(entry) {
		if !isSavedSecretVar(v) {
			continue
		}
		val, ok, err := lookup(v.Key)
		if err != nil {
			return "", fmt.Errorf("resolve prompted value %q: %w", v.Key, err)
		}
		if !ok {
			return "", fmt.Errorf("prompted value %q is not set", v.Key)
		}
		out = strings.Replace(out, v.Token, val, 1)
	}
	return out, nil
}

// HasPromptedArg reports whether entry still carries a saved-template placeholder.
func HasPromptedArg(entry string) bool { return hasSavedSecret(entry) }
