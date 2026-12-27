package e2e

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/test/e2e/testenv"
)

func openLiveStore(t *testing.T) *store.DB { return testenv.OpenLiveStore(t) }

func signHMAC(secret string, payload []byte) string { return testenv.SignHMAC(secret, payload) }
