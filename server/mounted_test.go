package main

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUpgradeRemovesFileIndexAndResolvesOldLinks(t *testing.T) {
	home := t.TempDir()
	f := startFixture(t, home)
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, "old.txt"), []byte("legacy link"), 0600); err != nil {
		t.Fatal(err)
	}
	root := as[map[string]string](t, f.json("POST", "storage", map[string]any{"path": d, "authorized": true}, 200))["id"]
	oldID := fid(root, "old.txt")
	if _, err := f.a.db.Exec("INSERT INTO files(id,root,rel,parent,name,kind,hash) VALUES(?,?,?,?,?,?,?)", oldID, root, "old.txt", ".", "old.txt", "documents", digest([]byte("legacy link"))); err != nil {
		t.Fatal(err)
	}
	f.close()
	f = startFixture(t, home)
	defer f.close()
	var remaining int
	if err := f.a.db.QueryRow("SELECT count(*) FROM files WHERE root=?", root).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatal("old file index retained", remaining, err)
	}
	s, body := f.call("GET", "downloads/"+oldID, nil, nil, true)
	if s != 200 || string(body) != "legacy link" {
		t.Fatal("old link unavailable", s)
	}
}

func TestMountedBrowsingAndSizeOnlyUpdates(t *testing.T) {
	f := startFixture(t, t.TempDir())
	defer f.close()
	outside := t.TempDir()
	nested := filepath.Join(outside, "A", "B")
	if err := os.MkdirAll(nested, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "nested.txt"), []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(outside, "note.txt")
	if err := os.WriteFile(file, []byte("abcdef"), 0600); err != nil {
		t.Fatal(err)
	}
	r := as[map[string]string](t, f.json("POST", "storage", map[string]any{"path": outside, "authorized": true}, 200))
	root := r["id"]
	list := func(folder string) []File {
		return as[struct{ Files []File }](t, f.json("GET", "files?root="+root+"&parent="+url.QueryEscape(folder)+"&sort=name", nil, 200)).Files
	}
	top := list(".")
	if len(top) != 3 || top[0].Name != "A" || top[0].SizeStatus != "pending" || top[1].Name != "Aether" || top[2].Name != "note.txt" || top[2].Hash != "" || top[2].ETag == "" {
		t.Fatal("first listing must work before statistics")
	}
	if files := list("A/B"); len(files) != 1 || files[0].Name != "nested.txt" {
		t.Fatal("nested listing unavailable")
	}
	note := top[2]
	code, body := f.call("GET", "downloads/"+note.ID, nil, map[string]string{"Range": "bytes=1-3", "If-Range": note.ETag}, true)
	if code != 206 || string(body) != "bcd" {
		t.Fatal("direct range", code, string(body))
	}
	rt, _ := f.a.root(root)
	if err := f.a.scan(rt); err != nil {
		t.Fatal(err)
	}
	if folder := list(".")[0]; folder.SizeStatus != "ready" || folder.Size != 5 {
		t.Fatal("folder size", folder)
	}
	var fileCount int
	if err := f.a.db.QueryRow("SELECT count(*) FROM files WHERE root=?", root).Scan(&fileCount); err != nil || fileCount != 0 {
		t.Fatal("unexpected per-file index", fileCount, err)
	}
	checkRoot := func(wantBytes, wantFiles int64) {
		t.Helper()
		var size, n int64
		if err := f.a.db.QueryRow("SELECT bytes,files FROM folder_sizes WHERE root=? AND rel='.'", root).Scan(&size, &n); err != nil || size != wantBytes || n != wantFiles {
			t.Fatal("root total", size, n, wantBytes, wantFiles, err)
		}
	}
	checkRoot(11, 2)
	if err := os.WriteFile(filepath.Join(nested, "nested.txt"), []byte("12345678"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.a.measureMount(f.a.ctx, rt, []string{"A/B/nested.txt"}); err != nil {
		t.Fatal(err)
	}
	checkRoot(14, 2)
	if err := os.Rename(filepath.Join(outside, "A"), filepath.Join(outside, "X")); err != nil {
		t.Fatal(err)
	}
	if err := f.a.measureMount(f.a.ctx, rt, []string{"A", "X"}); err != nil {
		t.Fatal(err)
	}
	checkRoot(14, 2)
	if err := os.Remove(filepath.Join(outside, "X", "B", "nested.txt")); err != nil {
		t.Fatal(err)
	}
	if err := f.a.measureMount(f.a.ctx, rt, []string{"X/B/nested.txt"}); err != nil {
		t.Fatal(err)
	}
	checkRoot(6, 1)
	modified := time.Now().Add(time.Hour)
	if err := os.Chtimes(file, modified, modified); err != nil {
		t.Fatal(err)
	}
	code, _ = f.call("GET", "downloads/"+note.ID, nil, map[string]string{"Range": "bytes=1-3", "If-Range": note.ETag}, true)
	if code != 200 {
		t.Fatal("changed range validator", code)
	}
	f.json("DELETE", "storage/"+root, nil, 200)
	f.json("GET", "files/"+note.ID, nil, 404)
}
