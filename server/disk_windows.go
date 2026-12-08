//go:build windows

package main

import "golang.org/x/sys/windows"

func diskSpace(p string) (int64, int64) {
	path, e := windows.UTF16PtrFromString(p)
	if e != nil {
		return 0, 0
	}
	var free, total, all uint64
	if windows.GetDiskFreeSpaceEx(path, &free, &total, &all) != nil {
		return 0, 0
	}
	return int64(total), int64(free)
}
