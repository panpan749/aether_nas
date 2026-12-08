package main

import (
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
)

const archivePrefix = "data-"
const archiveRoots = "SELECT id FROM archive_roots"
const sizeSchema = `CREATE TABLE IF NOT EXISTS folder_sizes(root TEXT,rel TEXT,parent TEXT,bytes INTEGER,files INTEGER,partial INTEGER,stamp INTEGER,PRIMARY KEY(root,rel)); CREATE INDEX IF NOT EXISTS by_parent ON folder_sizes(root,parent);`

func archiveID(owner string) string {
	if owner == "data" {
		return owner
	}
	return archivePrefix + owner
}
func isArchive(id string) bool { return id == "data" || strings.HasPrefix(id, archivePrefix) }
func ownerID(id string) string { return strings.TrimPrefix(id, archivePrefix) }

type workspaceMarker struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	ID      string `json:"id"`
}

func readMarker(work *os.Root) (workspaceMarker, error) {
	var m workspaceMarker
	if err := plainPath(work, "workspace.json"); err != nil {
		return m, err
	}
	f, err := work.Open("workspace.json")
	if err != nil {
		return m, err
	}
	defer f.Close()
	if err = json.NewDecoder(io.LimitReader(f, 4096)).Decode(&m); err != nil {
		return m, fail(409, "Aether 工作目录标识无效")
	}
	_, err = hex.DecodeString(m.ID)
	if m.Format != "aether-nas" || m.Version != 1 || len(m.ID) != 24 || err != nil {
		return m, fail(409, "此 Aether 文件夹不属于可识别的工作区")
	}
	return m, nil
}

func checkedWork(rt Root) (*os.Root, error) {
	root, err := openBoundary(rt.Path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err = plainPath(root, "Aether"); err != nil {
		return nil, err
	}
	work, err := root.OpenRoot("Aether")
	if err != nil {
		return nil, err
	}
	m, err := readMarker(work)
	if err != nil || m.ID != rt.ID {
		work.Close()
		if err != nil {
			return nil, err
		}
		return nil, fail(409, "托管目录的工作区标识已改变")
	}
	return work, nil
}

// The marker grants a previously detached directory its original, persistent identity.
func provisionWorkspace(rt Root) (Root, error) {
	root, err := openBoundary(rt.Path)
	if err != nil {
		return rt, err
	}
	defer root.Close()
	if err = root.Mkdir("Aether", 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return rt, err
	}
	if err = plainPath(root, "Aether"); err != nil {
		return rt, err
	}
	work, err := root.OpenRoot("Aether")
	if err != nil {
		return rt, fail(409, "同名 Aether 项目不是可用的工作目录")
	}
	defer work.Close()
	m, err := readMarker(work)
	if errors.Is(err, os.ErrNotExist) {
		entries, e := fs.ReadDir(work.FS(), ".")
		if e != nil {
			return rt, e
		}
		if len(entries) != 0 {
			return rt, fail(409, "已有 Aether 文件夹含有其他内容，请先为已有文件夹改名后再添加")
		}
		if rt.ID == "" {
			rt.ID = randomID(12)
		}
		m = workspaceMarker{Format: "aether-nas", Version: 1, ID: rt.ID}
		tmp := ".aether-layout-" + randomID(8)
		f, e := work.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return rt, e
		}
		defer work.Remove(tmp)
		e = json.NewEncoder(f).Encode(m)
		if e == nil {
			e = f.Sync()
		}
		closeErr := f.Close()
		if e != nil {
			return rt, e
		}
		if closeErr != nil {
			return rt, closeErr
		}
		if e = moveUnique(work, tmp, "workspace.json"); e != nil {
			return rt, e
		}
	} else if err != nil {
		return rt, err
	}
	if rt.ID != "" && rt.ID != m.ID {
		return rt, fail(409, "此目录的 Aether 工作区标识与登记记录不一致")
	}
	rt.ID = m.ID
	for _, dir := range []string{"Data", "Uploads", "Cache", "Cache/Thumbnails", "Trash"} {
		if err = ensureDir(work, dir); err != nil {
			return rt, err
		}
	}
	for _, dir := range folders {
		if err = ensureDir(work, "Data/"+dir); err != nil {
			return rt, err
		}
	}
	rt.DataRoot = archiveID(rt.ID)
	rt.DataPath = filepath.Join(rt.Path, "Aether", "Data")
	cache, err := openSizeCache(rt)
	if err != nil {
		return rt, err
	}
	cache.Close()
	return rt, nil
}

func openSizeCache(rt Root) (*sql.DB, error) {
	work, err := checkedWork(rt)
	if err != nil {
		return nil, err
	}
	defer work.Close()
	if err = plainPath(work, "Cache"); err != nil {
		return nil, err
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		err = plainPath(work, "Cache/folders.sqlite"+suffix)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", filepath.Join(work.Name(), "Cache", "folders.sqlite"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA busy_timeout=5000; PRAGMA journal_mode=WAL;" + sizeSchema); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func (a *App) registerWorkspace(rt Root) (Root, error) {
	rt, err := provisionWorkspace(rt)
	if err != nil {
		return rt, err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return rt, err
	}
	defer tx.Rollback()
	for _, row := range []Root{rt, {ID: rt.DataRoot, Name: "Data", Path: rt.DataPath}} {
		var oldPath string
		err = tx.QueryRow("SELECT path FROM roots WHERE id=?", row.ID).Scan(&oldPath)
		if err == nil && !strings.EqualFold(oldPath, row.Path) {
			return rt, fail(409, "同一 Aether 工作区已在其他目录托管")
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return rt, err
		}
		if _, err = tx.Exec("INSERT INTO roots(id,name,path) VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name", row.ID, row.Name, row.Path); err != nil {
			return rt, err
		}
	}
	return rt, tx.Commit()
}

func (a *App) allRoots() ([]Root, error) {
	rows, err := a.db.Query("SELECT id,name,path FROM roots ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Root{}
	for rows.Next() {
		var r Root
		if err = rows.Scan(&r.ID, &r.Name, &r.Path); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (a *App) initStorage(explicit bool) error {
	var old string
	err := a.db.QueryRow("SELECT path FROM roots WHERE id='data'").Scan(&old)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if old != "" && explicit && !strings.EqualFold(old, a.data) {
		return errors.New("状态目录已绑定其他旧版 Data 路径")
	}
	if old != "" {
		a.data = old
	}
	var detached, referenced bool
	if err = a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM kv WHERE key='legacy-detached'), EXISTS(SELECT 1 FROM uploads WHERE root='data') OR EXISTS(SELECT 1 FROM archive WHERE root='data') OR EXISTS(SELECT 1 FROM trash WHERE root='data')").Scan(&detached, &referenced); err != nil {
		return err
	}
	entries, readErr := os.ReadDir(a.data)
	customPath := old != "" && !strings.EqualFold(old, filepath.Join(a.home, "Data"))
	keep := explicit || (!detached && (len(entries) > 0 || referenced || customPath || (old != "" && readErr != nil)))
	if keep {
		if old == "" || explicit {
			if err = os.MkdirAll(a.data, 0700); err != nil {
				return err
			}
		}
		for _, dir := range []string{"uploads", "thumbs"} {
			if err = os.MkdirAll(filepath.Join(a.home, dir), 0700); err != nil {
				return err
			}
		}
		if _, err = a.db.Exec("INSERT OR IGNORE INTO roots VALUES('data','旧版 Data',?)", a.data); err != nil {
			return err
		}
	} else if old != "" {
		if _, err = a.db.Exec("DELETE FROM roots WHERE id='data'"); err != nil {
			return err
		}
	}
	roots, err := a.allRoots()
	if err != nil {
		return err
	}
	for _, r := range roots {
		if !isArchive(r.ID) {
			if _, e := a.registerWorkspace(r); e != nil {
				log.Printf("workspace %s: %v", r.Name, e)
			}
		}
	}
	return nil
}

func (a *App) chooseArchive(id string) (Root, error) {
	if id == "" {
		rows, err := a.db.Query("SELECT id FROM archive_roots ORDER BY id")
		if err != nil {
			return Root{}, err
		}
		var choices []string
		for rows.Next() {
			var k string
			if err = rows.Scan(&k); err != nil {
				rows.Close()
				return Root{}, err
			}
			choices = append(choices, k)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return Root{}, err
		}
		if len(choices) == 0 {
			return Root{}, fail(409, "请先在存储空间添加托管目录")
		}
		if len(choices) != 1 {
			return Root{}, fail(409, "请选择本次上传使用的托管目录")
		}
		id = choices[0]
	}
	if !isArchive(id) {
		id = archiveID(id)
	}
	r, err := a.root(id)
	if errors.Is(err, sql.ErrNoRows) {
		return Root{}, fail(409, "上传目标已取消托管或尚未就绪")
	}
	return r, err
}

func (a *App) privateDir(rootID, dir string) (*os.Root, error) {
	if rootID == "data" {
		if _, err := a.root("data"); err != nil {
			return nil, err
		}
		legacy := map[string]string{"Uploads": "uploads", "Cache/Thumbnails": "thumbs"}
		name, ok := legacy[dir]
		if !ok {
			return nil, os.ErrInvalid
		}
		return openBoundary(filepath.Join(a.home, name))
	}
	rt, err := a.root(ownerID(rootID))
	if err != nil {
		return nil, err
	}
	work, err := checkedWork(rt)
	if err != nil {
		return nil, err
	}
	defer work.Close()
	if err = plainPath(work, dir); err != nil {
		return nil, err
	}
	return work.OpenRoot(filepath.FromSlash(dir))
}

func (a *App) archiveBoundary(r Root) (*os.Root, error) {
	if r.ID == "data" {
		return openBoundary(r.Path)
	}
	return a.privateDir(r.ID, "Data")
}
