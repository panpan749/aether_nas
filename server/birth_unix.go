//go:build !windows

package main

import "io/fs"

func birthTime(st fs.FileInfo) int64 { return st.ModTime().UnixMilli() }
