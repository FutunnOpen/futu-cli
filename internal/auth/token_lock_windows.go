package auth

import (
	"os"

	"golang.org/x/sys/windows"
)

func lockTokenFile(file *os.File) error {
	const lockLength = 1
	return windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, lockLength, 0, &windows.Overlapped{})
}
