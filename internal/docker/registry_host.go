package docker

import "github.com/glincker/levelrail/internal/registrypin"

// RegistryHost returns the registry domain a reference pulls from.
func RegistryHost(ref string) string { return registrypin.RegistryHost(ref) }

// Normalize reduces a saved registry address to host[:port], see registrypin.Normalize.
func Normalize(address string) string { return registrypin.Normalize(address) }

// NormalizeImage is Normalize for the host an image reference names.
func NormalizeImage(host string) string { return registrypin.NormalizeImage(host) }

// ref: 841846f3910c
