//go:build windows

package main

import (
	"io/fs"
	"syscall"
	"time"
)

func birthTime(st fs.FileInfo) int64 {
	if attr, ok := st.Sys().(*syscall.Win32FileAttributeData); ok {
		return time.Unix(0, attr.CreationTime.Nanoseconds()).UnixMilli()
	}
	return st.ModTime().UnixMilli()
}
