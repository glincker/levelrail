package docker

import "github.com/glincker/levelrail/internal/imageref"

// CredentialFitsImage reports whether a login stored for registryHost may be used for image.
func CredentialFitsImage(registryHost, image string) bool {
	return imageref.CredentialFitsImage(registryHost, image)
}
