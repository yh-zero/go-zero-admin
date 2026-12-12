//go:build darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd

package tenantservicelogic

import (
	"os"
	"syscall"
)

func openLifecycleLock(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if err == syscall.EWOULDBLOCK {
			return nil, errLifecycleBusy
		}
		return nil, err
	}
	return f, nil
}
