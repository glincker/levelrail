//go:build windows

package telemetry

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// x/sys/windows has no wrapper for GlobalMemoryStatusEx, so it is called from kernel32 directly.
var procGlobalMemoryStatusEx = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

// memoryStatusEx mirrors the Win32 MEMORYSTATUSEX struct field for field.
type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

// platformHostMemory reads total and available physical memory from GlobalMemoryStatusEx.
func platformHostMemory() (totalBytes, availableBytes int64, err error) {
	st := memoryStatusEx{Length: uint32(unsafe.Sizeof(memoryStatusEx{}))}
	//nolint:gosec // the pointer is to a local struct the call fills synchronously
	if r, _, callErr := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&st))); r == 0 {
		return 0, 0, fmt.Errorf("telemetry: GlobalMemoryStatusEx: %w", callErr)
	}
	//nolint:gosec // physical memory sizes are far below math.MaxInt64
	return int64(st.TotalPhys), int64(st.AvailPhys), nil
}
