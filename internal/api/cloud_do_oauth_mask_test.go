package api

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/doauth"
	"github.com/glincker/levelrail/internal/secretmask"
)

func TestDOOAuthBundleMasksAreEvictable(t *testing.T) {
	newDOOAuthBundle("acct-1", doauth.Tokens{Access: "do-access-owned-0001", Refresh: "do-refresh-owned-0001", ExpiresIn: time.Hour}, "")
	for _, v := range []string{"do-access-owned-0001", "do-refresh-owned-0001"} {
		if !secretmask.Default().Owned(doOAuthMaskOwner("acct-1"), v) {
			t.Errorf("%q is not registered under an owner", v)
		}
		if got := secretmask.Mask(v); got == v {
			t.Errorf("%q is not masked", v)
		}
	}
}
