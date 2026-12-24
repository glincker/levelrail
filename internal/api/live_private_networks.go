package api

import (
	"context"

	"github.com/glincker/levelrail/internal/dataexport"
	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/kit/netguard"
)

var privateNetworkSettings = map[string]string{
	dataexport.AllowPrivateEnv:      runtimesettings.KeyExportAllowPrivate,
	platformimport.AllowPrivateEnv:  runtimesettings.KeyImportAllowPrivate,
	platformimport.AllowLoopbackEnv: runtimesettings.KeyImportAllowLoopback,
	netguard.AllowPrivateEnv:        runtimesettings.KeyNotifyAllowPrivate,
	lanDNSAllowPrivateEnv:           runtimesettings.KeyLANDNSAllowPrivate,
}

// attachPrivateNetworkSource lets a saved setting decide each private network opt-in per dial.
func (rt *Router) attachPrivateNetworkSource() {
	// ref: 4f4e87c27a02
	rs := rt.runtimeSettings
	netguard.SetAllowSource(func(name string) (allowed, known bool) {
		key, ok := privateNetworkSettings[name]
		if !ok {
			return false, false
		}
		v, saved, err := rs.Saved(context.Background(), key)
		if err != nil {
			return false, true
		}
		return v == "true", saved
	})
}
