//go:build linux

package gitwork

import (
	"os"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"
)

const reviewOpenFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

func linkReviewObject(file *os.File, target string) error {
	fdPath := "/proc/self/fd/" + strconv.FormatUint(uint64(file.Fd()), 10)
	return unix.Linkat(unix.AT_FDCWD, fdPath, unix.AT_FDCWD, target, unix.AT_SYMLINK_FOLLOW)
}
