package apiclient

import "testing"

// setTestHome points the home directory at dir on every OS: Windows reads USERPROFILE.
func setTestHome(t testing.TB, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}
