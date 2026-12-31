//go:build !darwin

package main

func newVMEnv(_ func(string) (string, bool)) (*vmEnv, error) { return nil, errVMUnsupported }

func newVMEnvWithoutLima(lookup func(string) (string, bool)) (*vmEnv, error) {
	return newVMEnv(lookup)
}
