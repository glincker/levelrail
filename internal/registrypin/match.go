package registrypin

import "strings"

// CredentialFitsImage reports whether a login stored for registryHost may be sent when
// pulling or querying image. A credential saved without a host is not restricted.
func CredentialFitsImage(registryHost, image string) bool {
	// ref: 1fec6c634192
	// ref: 320151d955e0
	// ref: 7be3e0a75916
	want := Normalize(registryHost)
	// A host that was typed but normalizes to nothing must not become "any registry".
	if want == "" && strings.TrimSpace(registryHost) != "" {
		return false
	}
	return want == "" || want == NormalizeImage(RegistryHost(image))
}
