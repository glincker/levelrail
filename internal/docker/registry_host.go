package docker

import "github.com/glincker/levelrail/internal/imageref"

// RegistryHost returns the registry domain a reference pulls from.
func RegistryHost(ref string) string { return imageref.RegistryHost(ref) }

// Normalize reduces a saved registry address to host[:port], see imageref.Normalize.
func Normalize(address string) string { return imageref.Normalize(address) }

// NormalizeImage is Normalize for the host an image reference names.
func NormalizeImage(host string) string { return imageref.NormalizeImage(host) }
