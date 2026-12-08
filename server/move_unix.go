//go:build !windows

package main

import "os"

func linkUnsupported(error) bool { return false }
func moveUnique(base *os.Root, from, to string) error {
	if e := noClobber(base, from, to); e != nil {
		return e
	}
	if e := base.Remove(from); e != nil {
		base.Remove(to)
		return e
	}
	return nil
}
