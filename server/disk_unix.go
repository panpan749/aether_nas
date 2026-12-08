//go:build !windows

package main

import "golang.org/x/sys/unix"

func diskSpace(p string) (int64, int64) {
	var s unix.Statfs_t
	if unix.Statfs(p, &s) != nil {
		return 0, 0
	}
	return int64(s.Blocks) * int64(s.Bsize), int64(s.Bavail) * int64(s.Bsize)
}
