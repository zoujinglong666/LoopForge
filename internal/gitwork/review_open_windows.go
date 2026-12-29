//go:build windows

package gitwork

import (
	"errors"
	"os"
)

const reviewOpenFlags = 0

func linkReviewObject(_ *os.File, _ string) error {
	return errors.New("hardlink from open descriptor is only supported on linux")
}
