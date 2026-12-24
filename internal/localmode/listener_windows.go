//go:build windows

package localmode

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	tcpTableOwnerPidListener = 3
	// MIB_TCPROW_OWNER_PID is six DWORDs: state, local address and port, remote address and port, pid.
	tcpRowSize = 24
)

var getExtendedTCPTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

func tcpListenerTable() ([]byte, error) {
	size := uint32(16 * 1024)
	for range 5 {
		buf := make([]byte, size)
		ret, _, _ := getExtendedTCPTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), //nolint:gosec // documented Win32 calling convention
			0, uintptr(windows.AF_INET), tcpTableOwnerPidListener, 0)
		switch errno := syscall.Errno(ret); {
		case ret == 0:
			return buf, nil
		case !errors.Is(errno, windows.ERROR_INSUFFICIENT_BUFFER):
			return nil, fmt.Errorf("list tcp listeners: %w", errno)
		}
	}
	return nil, errors.New("list tcp listeners: the table kept growing")
}

func ownsLoopbackPort(_ context.Context, st State, port int) (bool, error) {
	if !StartedBefore(st.ChildPID, st.Started) {
		return false, nil
	}
	buf, err := tcpListenerTable()
	if err != nil {
		return false, err
	}
	exact := false
	for i := range int(binary.LittleEndian.Uint32(buf)) {
		row := buf[4+i*tcpRowSize:][:tcpRowSize]
		// Address and port are in network byte order.
		addr := [4]byte(row[4:8])
		loopback := addr == [4]byte{127, 0, 0, 1}
		if int(binary.BigEndian.Uint16(row[8:10])) != port || (!loopback && addr != [4]byte{}) {
			continue
		}
		if int(binary.LittleEndian.Uint32(row[20:24])) != st.ChildPID {
			return false, nil
		}
		exact = exact || loopback
	}
	return exact, nil
}
