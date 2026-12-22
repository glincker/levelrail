package api

import "crypto/tls"

// Home gear ships self-signed certificates, and this check only asks whether it answers.
func selfSignedDeviceTLS() *tls.Config {
	return &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS10} //nolint:gosec // reachability only, nothing is sent or trusted
}
