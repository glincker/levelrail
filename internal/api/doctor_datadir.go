package api

import (
	"context"
	"fmt"
	"os"
	"runtime"
)

// doctorCheckDataDirAccess warns when other local users can reach the data directory.
func (rt *Router) doctorCheckDataDirAccess(_ context.Context) doctorCheckResource {
	// ref: b845f80bd89e
	const code, name = "data_dir_access", "Data directory permissions"
	if rt.dataDir == "" || runtime.GOOS == "windows" {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: "not checked on this server"}
	}
	st, err := os.Stat(rt.dataDir)
	if err != nil {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: "could not read the data directory"}
	}
	if st.Mode().Perm()&0o007 == 0 {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "not accessible to other users"}
	}
	return doctorCheckResource{
		Code: code, Name: name, Status: doctorStatusWarn,
		Message:  fmt.Sprintf("%s has mode %o, open to every local user", rt.dataDir, st.Mode().Perm()),
		Fix:      "chmod o-rwx " + rt.dataDir,
		DocsPath: "/troubleshooting",
	}
}
