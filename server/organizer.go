package main

import (
	"errors"
	"net/http"
	"os"
	"path"
	"time"
)

type logItem struct {
	Root    string `json:"root"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Path    string `json:"path"`
	Created int64  `json:"created"`
	Undone  bool   `json:"undone"`
}

func (a *App) logs(w http.ResponseWriter, query string) error {
	rows, e := a.db.Query(query)
	if e != nil {
		return e
	}
	defer rows.Close()
	out := []logItem{}
	for rows.Next() {
		var x logItem
		if e = rows.Scan(&x.ID, &x.Name, &x.Path, &x.Created, &x.Undone, &x.Root); e != nil {
			return e
		}
		out = append(out, x)
	}
	return reply(w, out)
}
func (a *App) archives(w http.ResponseWriter, r *http.Request) error {
	return a.logs(w, "SELECT id,name,rel,created,undone,root FROM archive WHERE root IN (SELECT id FROM roots) ORDER BY created DESC")
}
func (a *App) listTrash(w http.ResponseWriter, r *http.Request) error {
	return a.logs(w, "SELECT id,name,rel,created,0,root FROM trash WHERE root IN (SELECT id FROM roots) ORDER BY created DESC")
}
func (a *App) trashPaths(id, rel string) (*os.Root, string, string, error) {
	rt, e := a.root(ownerID(id))
	if e != nil {
		return nil, "", "", e
	}
	base, e := openBoundary(rt.Path)
	if e != nil {
		return nil, "", "", e
	}
	dir := ".aether-trash"
	if id != "data" {
		work, err := checkedWork(rt)
		if err != nil {
			base.Close()
			return nil, "", "", err
		}
		work.Close()
		dir = "Aether/Trash"
		if isArchive(id) {
			rel = "Aether/Data/" + rel
		}
	}
	if e = ensureDir(base, dir); e != nil {
		base.Close()
		return nil, "", "", e
	}
	return base, rel, dir, nil
}
func (a *App) trashFile(w http.ResponseWriter, r *http.Request) error {
	if r.URL.Query().Get("confirm") != "true" {
		return fail(400, "请确认移入回收站")
	}
	a.fsMu.Lock()
	defer a.fsMu.Unlock()
	f, e := a.getFile(r.PathValue("id"))
	if e != nil {
		return e
	}
	if f.Kind == "folder" {
		return fail(400, "请选择文件")
	}
	base, from, trashDir, e := a.trashPaths(f.Root, f.Rel)
	if e != nil {
		return e
	}
	defer base.Close()
	if e = plainPath(base, from); e != nil {
		return e
	}
	id := randomID(16)
	to := trashDir + "/" + id
	if _, e = a.db.Exec("INSERT INTO trash VALUES(?,?,?,?,?)", id, f.Root, f.Rel, f.Name, time.Now().UnixMilli()); e != nil {
		return e
	}
	if e = moveUnique(base, from, to); e != nil {
		a.db.Exec("DELETE FROM trash WHERE id=?", id)
		return e
	}
	if _, e = a.db.Exec("DELETE FROM files WHERE id=?", f.ID); e != nil {
		return e
	}
	a.schedulePath(f.Root, f.Rel)
	a.events.emit("files")
	return reply(w, true)
}
func (a *App) restore(w http.ResponseWriter, r *http.Request) error {
	a.fsMu.Lock()
	defer a.fsMu.Unlock()
	id := r.PathValue("id")
	var root, rel string
	if e := a.db.QueryRow("SELECT root,rel FROM trash WHERE id=?", id).Scan(&root, &rel); e != nil {
		return e
	}
	base, to, trashDir, e := a.trashPaths(root, rel)
	if e != nil {
		return e
	}
	defer base.Close()
	if e = ensureDir(base, path.Dir(to)); e != nil {
		return e
	}
	src := trashDir + "/" + id
	if _, err := base.Lstat(src); os.IsNotExist(err) && !isArchive(root) {
		src = ".aether-trash/" + id
	}
	if e = plainPath(base, src); e != nil {
		return e
	}
	if e = moveUnique(base, src, to); e != nil {
		if errors.Is(e, os.ErrExist) {
			return fail(409, "原位置已有同名文件")
		}
		return e
	}
	if _, e = a.db.Exec("DELETE FROM trash WHERE id=?", id); e != nil {
		return e
	}
	a.schedulePath(root, rel)
	a.events.emit("files")
	return reply(w, true)
}
func (a *App) undo(w http.ResponseWriter, r *http.Request) error {
	a.fsMu.Lock()
	defer a.fsMu.Unlock()
	var fileID, name, rel, original string
	id := r.PathValue("id")
	if e := a.db.QueryRow("SELECT a.file_id,a.name,a.rel,h.hash FROM archive a JOIN archive_hash h ON h.id=a.id WHERE a.id=? AND a.undone=0", id).Scan(&fileID, &name, &rel, &original); e != nil {
		return e
	}
	f, e := a.getFile(fileID)
	if e != nil {
		return e
	}
	if f.Source != "upload" || f.Hash != original {
		return fail(409, "文件已变更，无法撤销归档")
	}
	rt, e := a.root(f.Root)
	if e != nil {
		return e
	}
	base, e := a.archiveBoundary(rt)
	if e != nil {
		return e
	}
	defer base.Close()
	if e = plainPath(base, rel); e != nil {
		return e
	}
	if e = ensureDir(base, "Inbox"); e != nil {
		return e
	}
	to, e := freeName(base, "Inbox/"+name)
	if e != nil {
		return e
	}
	if e = moveUnique(base, rel, to); e != nil {
		return e
	}
	_, e = a.db.Exec("UPDATE archive SET undone=1 WHERE id=?", id)
	a.schedulePath(f.Root, rel)
	a.schedulePath(f.Root, to)
	a.events.emit("files")
	if e != nil {
		return e
	}
	return reply(w, map[string]string{"path": to})
}
