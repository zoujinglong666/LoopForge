//go:build windows

package gitwork

import "os"

// Local Windows runs are single-process; keep the lock interface no-op so the
// platform server can start outside Docker on Windows.
func tryLockFile(_ *os.File) (bool, error) { return true, nil }

func unlockFile(_ *os.File) error { return nil }
