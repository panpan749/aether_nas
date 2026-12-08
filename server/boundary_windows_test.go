//go:build windows

package main

import (
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestJunctionExcludedFromData(t *testing.T) {
	f := startFixture(t, t.TempDir())
	defer f.close()
	outside := t.TempDir()
	if e := os.WriteFile(filepath.Join(outside, "photo.png"), photoBytes(), 0600); e != nil {
		t.Fatal(e)
	}
	junction := filepath.Join(f.a.data, "external-link")
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "$ErrorActionPreference='Stop'; New-Item -ItemType Junction -Path $env:AETHER_TEST_JUNCTION -Target $env:AETHER_TEST_OUTSIDE | Out-Null")
	cmd.Env = append(os.Environ(), "AETHER_TEST_JUNCTION="+junction, "AETHER_TEST_OUTSIDE="+outside)
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("create test junction: %s: %v", out, e)
	}
	defer os.Remove(junction)
	f.scan()
	var count int
	if e := f.a.db.QueryRow("SELECT count(*) FROM files WHERE root='data'").Scan(&count); e != nil || count != 0 {
		t.Fatal("junction entered Data index", count, e)
	}
	if fp, e := f.a.openFile(File{Root: "data", Rel: "external-link/photo.png"}); e == nil {
		fp.Close()
		t.Fatal("junction was readable via Data")
	}
}

func TestMountedSizeWithExclusiveFileAndNativeChanges(t *testing.T) {
	f := startFixture(t, t.TempDir())
	defer f.close()
	dir := t.TempDir()
	target := filepath.Join(dir, "locked.bin")
	if err := os.WriteFile(target, []byte("locked payload"), 0600); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(target)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	root := as[map[string]string](t, f.json("POST", "storage", map[string]any{"authorized": true, "path": dir}, 200))["id"]
	rt, err := f.a.root(root)
	if err != nil {
		t.Fatal(err)
	}
	f.a.startMount(rt)
	waitSize := func(want int) {
		t.Helper()
		deadline := time.Now().Add(9 * time.Second)
		for time.Now().Before(deadline) {
			var size int
			if f.a.db.QueryRow("SELECT bytes FROM folder_sizes WHERE root=? AND rel='.'", root).Scan(&size) == nil && size == want {
				return
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatal("unobserved directory size", want)
	}
	waitSize(14)
	list := as[struct{ Files []File }](t, f.json("GET", "files?root="+root+"&parent=.", nil, 200))
	if len(list.Files) != 2 || list.Files[0].Name != "Aether" || list.Files[1].Hash != "" || list.Files[1].Size != 14 {
		t.Fatal("listing required a readable file")
	}
	a := filepath.Join(dir, "sub")
	if err := os.Mkdir(a, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a, "added.txt"), []byte("123"), 0600); err != nil {
		t.Fatal(err)
	}
	waitSize(17)
	if err := os.Remove(filepath.Join(a, "added.txt")); err != nil {
		t.Fatal(err)
	}
	waitSize(14)
}
