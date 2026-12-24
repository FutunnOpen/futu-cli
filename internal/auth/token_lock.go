package auth

import (
	"fmt"
	"os"
)

const tokenLockSuffix = ".lock"

// withTokenFileLock serializes token commits across CLI processes. Readers
// still use the token file directly, and no lock is held during an OAuth request.
func withTokenFileLock(path string, commit func() error) error {
	if err := ensureParentDir(path); err != nil {
		return err
	}
	lock, err := os.OpenFile(path+tokenLockSuffix, os.O_CREATE|os.O_RDWR, tokenFilePermissions)
	if err != nil {
		return fmt.Errorf("open token lock: %w", err)
	}
	// Closing releases the lock. Keep the file so all writers lock the same inode.
	defer lock.Close()
	if err := lockTokenFile(lock); err != nil {
		return fmt.Errorf("lock token file: %w", err)
	}
	return commit()
}
