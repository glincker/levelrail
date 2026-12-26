package api

import "testing"

func TestInvalidBranchMessage(t *testing.T) {
	t.Parallel()
	for branch, ok := range map[string]bool{"": true, "main": true, "feat/x_1": true, "my branch": false, "-x": false, "a..b": false, "a:b": false} {
		if got := invalidBranchMessage(branch) == ""; got != ok {
			t.Errorf("invalidBranchMessage(%q) accepted = %v, want %v", branch, got, ok)
		}
	}
}
