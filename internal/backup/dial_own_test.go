package backup

import (
	"errors"
	"syscall"
	"testing"

	"github.com/glincker/levelrail/kit/netguard"
)

func TestDialControlsRefuseOwnUnpublishedPorts(t *testing.T) {
	t.Setenv("APP_PUBLIC_HOST", "93.184.216.34")
	t.Setenv(netguard.AllowServerAddressEnv, "")
	for name, control := range map[string]func(string, string, syscall.RawConn) error{
		"webdav": davDialControl, "azure": azureDialControl, "sftp": sftpDialControl,
	} {
		if err := control("tcp", "93.184.216.34:443", nil); err != nil {
			t.Errorf("%s 443: %v", name, err)
		}
		if err := control("tcp", "93.184.216.34:5432", nil); !errors.Is(err, netguard.ErrBlockedAddress) {
			t.Errorf("%s 5432: err = %v, want ErrBlockedAddress", name, err)
		}
	}
}
