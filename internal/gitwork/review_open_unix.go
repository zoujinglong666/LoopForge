//go:build !linux && !windows

package gitwork

import (
	"errors"
	"os"
	"syscall"
)

const reviewOpenFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

func linkReviewObject(_ *os.File, _ string) error {
	return errors.New("hardlink from open descriptor is only supported on linux")
}
