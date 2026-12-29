//go:build windows

package preview

import "os"

func isHardlink(_ os.FileInfo) bool { return false }
