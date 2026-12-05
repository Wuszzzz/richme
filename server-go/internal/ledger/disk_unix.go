//go:build linux || darwin

package ledger

import "syscall"

func diskAvailable(path string) (uint64, error) {
	var info syscall.Statfs_t
	e := syscall.Statfs(path, &info)
	if e != nil {
		return 0, e
	}
	return uint64(info.Bavail) * uint64(info.Bsize), nil
}
