package docker

import "github.com/glincker/levelrail/internal/registrypin"

// CredentialFitsImage reports whether a login stored for registryHost may be used for image.
func CredentialFitsImage(registryHost, image string) bool {
	// ref: 7be3e0a75916
	return registrypin.CredentialFitsImage(registryHost, image)
}
