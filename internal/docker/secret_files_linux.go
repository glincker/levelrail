package docker

import "syscall"

const (
	tmpfsMagic = 0x01021994
	ramfsMagic = 0x858458f6
)

func isMemoryBacked(dir string) (bool, error) {
	// ref: 4a4c6bb3dbb3
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return false, err
	}
	magic := uint32(st.Type) //nolint:gosec,unconvert // the field's width differs per architecture
	return magic == tmpfsMagic || magic == ramfsMagic, nil
}
