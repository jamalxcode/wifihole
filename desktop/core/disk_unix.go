//go:build !windows

package core

import "syscall"

func freeSpace(dir string) (int64, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(dir, &s); err != nil {
		return 0, err
	}
	return int64(s.Bavail) * int64(s.Bsize), nil
}

func hideFolder(string) {} // the dot in front is enough

func onlyMe(string) {} // the files are made readable by this user alone
