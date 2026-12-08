package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func startWorkspaceFixture(t *testing.T, home string) *fixture {
	t.Helper()
	configureTestAccount(t)
	a, err := newApp(home, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return authenticatedFixture(t, home, a)
}

func TestWorkspaceArchiveLifecycle(t *testing.T) {
	home := t.TempDir()
	f := startWorkspaceFixture(t, home)
	defer func() { f.close() }()
	add := func(dir string) Root {
		t.Helper()
		return as[Root](t, f.json("POST", "storage", map[string]any{"path": dir, "authorized": true}, 200))
	}
	assertFile := func(name string, want []byte) {
		t.Helper()
		got, err := os.ReadFile(name)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s: content mismatch, %v", name, err)
		}
	}
	top := func(root, parent string) []File {
		return as[struct{ Files []File }](t, f.json("GET", "files?root="+root+"&parent="+parent, nil, 200)).Files
	}
	if roots := as[[]Root](t, f.json("GET", "storage", nil, 200)); len(roots) != 0 {
		t.Fatal(roots)
	}
	request := map[string]any{"name": "report.txt", "size": 5}
	f.json("POST", "uploads/init", request, 409)
	first, second := t.TempDir(), t.TempDir()
	original := filepath.Join(first, "report.txt")
	if err := os.WriteFile(original, []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	a := add(first)
	if a.DataPath != filepath.Join(first, "Aether", "Data") {
		t.Fatal(a)
	}
	u := as[Upload](t, f.json("POST", "uploads/init", request, 200))
	if u.Root != a.DataRoot || f.part(u, 0, []byte("first")) != 200 {
		t.Fatal("single destination", u)
	}
	parts, err := os.ReadDir(filepath.Join(first, "Aether", "Uploads", u.ID))
	if err != nil || len(parts) != 1 {
		t.Fatal("temporary payload location", err)
	}
	f.json("POST", "uploads/"+u.ID+"/pause", nil, 200)
	b := add(second)
	if b.DataRoot == a.DataRoot {
		t.Fatal("duplicate archive id")
	}
	f.json("POST", "uploads/init", request, 409)
	f.json("DELETE", "storage/"+a.ID, nil, 409)
	f.close()
	f = startWorkspaceFixture(t, home)
	status := as[Upload](t, f.json("GET", "uploads/"+u.ID+"/status", nil, 200))
	if status.Root != a.DataRoot || status.Status != "paused" || status.Done != 5 {
		t.Fatal(status)
	}
	f.json("POST", "uploads/"+u.ID+"/resume", nil, 200)
	u = f.finish(u)
	request["root"] = b.ID
	v := as[Upload](t, f.json("POST", "uploads/init", request, 200))
	if f.part(v, 0, []byte("other")) != 200 {
		t.Fatal("second upload")
	}
	v = f.finish(v)
	if u.Planned != v.Planned || !strings.HasPrefix(u.Planned, "Documents/") || u.FileID == v.FileID || v.Root != b.DataRoot {
		t.Fatal("distinct targets", u, v)
	}
	one := filepath.Join(a.DataPath, filepath.FromSlash(u.Planned))
	two := filepath.Join(b.DataPath, filepath.FromSlash(v.Planned))
	assertFile(one, []byte("first"))
	assertFile(two, []byte("other"))
	assertFile(original, []byte("unchanged"))
	f.scan()
	if roots := as[[]Root](t, f.json("GET", "storage", nil, 200)); len(roots) != 2 {
		t.Fatal(roots)
	}
	if folders := top(a.ID, "Aether"); len(folders) != 1 || folders[0].Name != "Data" || folders[0].Root != a.DataRoot {
		t.Fatal(folders)
	}
	if entries := top(a.ID, "Aether/Data"); len(entries) != len(folders) {
		t.Fatal(entries)
	}
	f.json("GET", "files?root="+a.ID+"&parent=Aether/Cache", nil, 400)
	if _, err := os.Stat(filepath.Join(home, "Data")); !os.IsNotExist(err) {
		t.Fatal("unexpected default Data", err)
	}
	if _, err := os.Stat(filepath.Join(first, "Aether", "Cache", "folders.sqlite")); err != nil {
		t.Fatal(err)
	}
	f.json("DELETE", "files/"+u.FileID+"?confirm=true", nil, 200)
	trash := as[[]logItem](t, f.json("GET", "trash", nil, 200))
	if len(trash) != 1 || trash[0].Root != a.DataRoot {
		t.Fatal(trash)
	}
	assertFile(filepath.Join(first, "Aether", "Trash", trash[0].ID), []byte("first"))
	f.json("POST", "trash/"+trash[0].ID+"/restore", nil, 200)
	assertFile(one, []byte("first"))
	f.json("DELETE", "storage/"+a.ID, nil, 200)
	f.json("GET", "files/"+u.FileID, nil, 404)
	assertFile(one, []byte("first"))
	assertFile(original, []byte("unchanged"))
	again := add(first)
	if again.ID != a.ID || again.DataRoot != a.DataRoot {
		t.Fatal("changed mount identity", again)
	}
	f.scan()
	f.json("POST", "organizer/"+u.ID+"/undo", nil, 200)
	assertFile(filepath.Join(a.DataPath, "Inbox", "report.txt"), []byte("first"))
	assertFile(two, []byte("other"))
}

func TestWorkspacePreservesExistingFolderAndLegacyArchive(t *testing.T) {
	home := t.TempDir()
	legacy := startFixture(t, home)
	legacy.close()
	check := startWorkspaceFixture(t, home)
	if got := as[[]Root](t, check.json("GET", "storage", nil, 200)); len(got) != 0 {
		t.Fatal("empty old default still registered", got)
	}
	check.close()
	name := filepath.Join(home, "Data", "earlier.txt")
	if err := os.WriteFile(name, []byte("earlier"), 0600); err != nil {
		t.Fatal(err)
	}
	f := startWorkspaceFixture(t, home)
	defer func() { f.close() }()
	if got := as[[]Root](t, f.json("GET", "storage", nil, 200)); len(got) != 1 || got[0].DataPath != filepath.Dir(name) {
		t.Fatal(got)
	}
	f.json("DELETE", "storage/data", nil, 200)
	f.close()
	f = startWorkspaceFixture(t, home)
	if got := as[[]Root](t, f.json("GET", "storage", nil, 200)); len(got) != 0 {
		t.Fatal("detached legacy root reappeared", got)
	}
	if got, err := os.ReadFile(name); err != nil || string(got) != "earlier" {
		t.Fatal("legacy content", err)
	}
	dir := t.TempDir()
	work := filepath.Join(dir, "Aether")
	if err := os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "notes.txt"), []byte("mine"), 0600); err != nil {
		t.Fatal(err)
	}
	f.json("POST", "storage", map[string]any{"authorized": true, "path": dir}, 409)
	entries, err := os.ReadDir(work)
	if err != nil || len(entries) != 1 || entries[0].Name() != "notes.txt" {
		t.Fatal("existing content changed", entries, err)
	}
}
