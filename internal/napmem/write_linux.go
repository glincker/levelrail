package napmem

import "syscall"

// writeOnce uses a raw write: os.File would retry EAGAIN through the poller.
func writeOnce(path, value string) error {
	// ref: 6cebcd9fed96
	fd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer func() { _ = syscall.Close(fd) }()
	_, err = syscall.Write(fd, []byte(value))
	return err
}
