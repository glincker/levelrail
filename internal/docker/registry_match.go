package docker

import "github.com/glincker/levelrail/internal/registryhost"

// CredentialFitsImage reports whether a login stored for registryHost may be sent when
// pulling or querying image. A credential saved without a host is not restricted.
func CredentialFitsImage(registryHost, image string) bool {
	want := registryhost.Normalize(registryHost)
	return want == "" || want == registryhost.NormalizeImage(RegistryHost(image))
}
