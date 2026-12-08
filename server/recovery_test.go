package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIncrementalDirectorySizes(t *testing.T) {
	f := startFixture(t, t.TempDir())
	defer f.close()
	rt, _ := f.a.root("data")
	target := filepath.Join(rt.Path, "A", "B")
	os.MkdirAll(target, 0700)
	os.WriteFile(filepath.Join(target, "note.txt"), []byte("abc"), 0600)
	if e := f.a.scanTree(rt, "A/B/note.txt"); e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{"A", "A/B"} {
		folder, e := f.a.getFile(fid("data", p))
		if e != nil || folder.Size != 3 {
			t.Fatal(p, folder, e)
		}
	}
	os.Remove(filepath.Join(target, "note.txt"))
	if e := f.a.scanTree(rt, "A/B/note.txt"); e != nil {
		t.Fatal(e)
	}
	folder, _ := f.a.getFile(fid("data", "A"))
	if folder.Size != 0 {
		t.Fatal("stale ancestor size")
	}
}
func TestPublishedFileAndBrowserSessionSurviveRestart(t *testing.T) {
	home := t.TempDir()
	f := startFixture(t, home)
	payload := []byte("recovered bytes")
	u := f.init("saved.txt", payload, "rename")
	f.part(u, 0, payload)
	base, e := openBoundary(f.a.data)
	if e != nil {
		t.Fatal(e)
	}
	ensureDir(base, ".aether-staging")
	ensureDir(base, "Documents")
	stage := ".aether-staging/" + u.ID
	fp, e := base.Create(stage)
	if e != nil {
		t.Fatal(e)
	}
	fp.Write(payload)
	fp.Close()
	planned := "Documents/saved.txt"
	if e = noClobber(base, stage, planned); e != nil {
		t.Fatal(e)
	}
	base.Close()
	_, e = f.a.db.Exec("UPDATE uploads SET status='publishing',planned=?,hash=? WHERE id=?", planned, digest(payload), u.ID)
	if e != nil {
		t.Fatal(e)
	}
	cookie := f.cookie.Value
	f.close()
	f = startFixture(t, home)
	defer f.close()
	f.a.recoverPublishing()
	status := as[Upload](t, f.json("GET", "uploads/"+u.ID+"/status", nil, 200))
	if status.Status != "completed" || status.Planned != planned {
		t.Fatal(status)
	}
	code, _ := f.call("GET", "files", nil, map[string]string{"Cookie": "aether_session=" + cookie}, false)
	if code != 200 {
		t.Fatal("lost session after restart")
	}
	f.json("DELETE", "uploads/"+u.ID, nil, 200)
	f.json("POST", "organizer/"+u.ID+"/undo", nil, 200)
}
