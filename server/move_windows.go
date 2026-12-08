//go:build windows

package main

import (
	"encoding/binary"
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"path"
	"unsafe"
)

func linkUnsupported(e error) bool {
	return errors.Is(e, windows.ERROR_NOT_SUPPORTED) || errors.Is(e, windows.ERROR_INVALID_FUNCTION)
}

// Use directory handles resolved by os.Root. A zero ReplaceIfExists flag keeps a
// competing destination intact on NTFS and on removable filesystems such as exFAT.
func moveUnique(base *os.Root, from, to string) error {
	oldDir, e := base.Open(path.Dir(from))
	if e != nil {
		return e
	}
	defer oldDir.Close()
	newDir, e := base.Open(path.Dir(to))
	if e != nil {
		return e
	}
	defer newDir.Close()
	name, e := windows.NewNTUnicodeString(path.Base(from))
	if e != nil {
		return e
	}
	attrs := windows.OBJECT_ATTRIBUTES{RootDirectory: windows.Handle(oldDir.Fd()), ObjectName: name, Attributes: windows.OBJ_CASE_INSENSITIVE}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	var handle windows.Handle
	var status windows.IO_STATUS_BLOCK
	e = windows.NtCreateFile(&handle, windows.DELETE|windows.SYNCHRONIZE, &attrs, &status, nil, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, windows.FILE_OPEN, windows.FILE_OPEN_REPARSE_POINT|windows.FILE_NON_DIRECTORY_FILE|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	if e != nil {
		return nativeError(e)
	}
	defer windows.CloseHandle(handle)
	type renameInfo struct {
		Replace   uint32
		Directory windows.Handle
		Bytes     uint32
		First     uint16
	}
	target, e := windows.UTF16FromString(path.Base(to))
	if e != nil {
		return e
	}
	target = target[:len(target)-1]
	var layout renameInfo
	offset := int(unsafe.Offsetof(layout.First))
	size := offset + len(target)*2
	buf := make([]byte, max(size, int(unsafe.Sizeof(layout))))
	info := (*renameInfo)(unsafe.Pointer(&buf[0]))
	info.Directory = windows.Handle(newDir.Fd())
	info.Bytes = uint32(len(target) * 2)
	for i, c := range target {
		binary.LittleEndian.PutUint16(buf[offset+i*2:], c)
	}
	return nativeError(windows.NtSetInformationFile(handle, &status, &buf[0], uint32(size), windows.FileRenameInformation))
}
func nativeError(e error) error {
	if status, ok := e.(windows.NTStatus); ok {
		return status.Errno()
	}
	return e
}
