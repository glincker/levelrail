//go:build windows

package selfupgrade

// Lock is a no-op: the control plane is never upgraded on a Windows host.
func Lock(string) (func(), error) {
	// ref: 319c77d08b0c
	return func() {}, nil
}
