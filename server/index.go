package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"github.com/fsnotify/fsnotify"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Root struct {
	DataRoot   string `json:"dataRoot,omitempty"`
	DataPath   string `json:"dataPath,omitempty"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	Path       string `json:"path"`
	Total      int64  `json:"total"`
	Free       int64  `json:"free"`
	Count      int    `json:"count"`
	Bytes      int64  `json:"bytes"`
	SizeStatus string `json:"sizeStatus,omitempty"`
}
type File struct {
	ID         string `json:"id"`
	Root       string `json:"root"`
	Rel        string `json:"path"`
	Parent     string `json:"parent"`
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	Kind       string `json:"kind"`
	Mime       string `json:"mime"`
	Mtime      int64  `json:"modified"`
	Created    int64  `json:"created"`
	Hash       string `json:"hash"`
	Source     string `json:"source"`
	Taken      int64  `json:"taken,omitempty"`
	Camera     string `json:"camera,omitempty"`
	SizeStatus string `json:"sizeStatus,omitempty"`
	ETag       string `json:"etag,omitempty"`
}

const fields = "id,root,rel,parent,name,size,kind,mime,mtime,created,hash,source,coalesce((SELECT taken FROM photo_meta WHERE file_id=files.id),0),coalesce((SELECT camera FROM photo_meta WHERE file_id=files.id),'')"

type scanner interface{ Scan(...any) error }

func readFile(s scanner) (f File, e error) {
	e = s.Scan(&f.ID, &f.Root, &f.Rel, &f.Parent, &f.Name, &f.Size, &f.Kind, &f.Mime, &f.Mtime, &f.Created, &f.Hash, &f.Source, &f.Taken, &f.Camera)
	return
}
func (a *App) getFile(id string) (File, error) {
	if strings.HasPrefix(id, "m.") {
		return a.mountedFile(id)
	}
	f, err := a.indexedFile(id)
	if errors.Is(err, sql.ErrNoRows) {
		return a.oldMountedFile(id)
	}
	return f, err
}
func (a *App) indexedFile(id string) (File, error) {
	return readFile(a.db.QueryRow("SELECT "+fields+" FROM files WHERE id=?", id))
}
func fid(root, rel string) string {
	h := sha256.Sum256([]byte(root + "\x00" + rel))
	return hex.EncodeToString(h[:16])
}
func within(base, p string) bool {
	r, e := filepath.Rel(base, p)
	return e == nil && filepath.IsLocal(r)
}
func privateRel(rel string) bool {
	for _, p := range strings.Split(filepath.ToSlash(rel), "/") {
		if strings.HasPrefix(strings.ToLower(p), ".aether-") {
			return true
		}
	}
	return false
}
func validName(s string) bool {
	return s != "" && s != "." && s != ".." && filepath.IsLocal(s) && !strings.ContainsAny(s, "/\\:\x00<>\"|?*") && !strings.HasSuffix(s, ".") && !strings.HasSuffix(s, " ") && !privateRel(s) && len(s) <= 220
}
func openBoundary(base string) (*os.Root, error) {
	canonical, e := filepath.EvalSymlinks(base)
	if e != nil {
		return nil, e
	}
	if !strings.EqualFold(canonical, base) {
		return nil, fail(403, "托管路径已改变")
	}
	return os.OpenRoot(base)
}
func (a *App) root(id string) (Root, error) {
	var rt Root
	e := a.db.QueryRow("SELECT id,name,path FROM roots WHERE id=?", id).Scan(&rt.ID, &rt.Name, &rt.Path)
	return rt, e
}
func (a *App) roots() ([]Root, error) {
	rows, e := a.db.Query(`SELECT r.id,r.name,r.path,coalesce(d.id,''),coalesce(d.path,''),
		coalesce(s.files,0)+(SELECT count(*) FROM files WHERE root=d.id AND kind!='folder'),
		coalesce(s.bytes,0)+(SELECT coalesce(sum(size),0) FROM files WHERE root=d.id AND kind!='folder'),
		CASE WHEN r.id='data' THEN '' WHEN s.root IS NULL THEN 'pending' WHEN s.partial THEN 'partial' ELSE 'ready' END
		FROM roots r LEFT JOIN roots d ON d.id=CASE WHEN r.id='data' THEN 'data' ELSE 'data-'||r.id END
		LEFT JOIN folder_sizes s ON s.root=r.id AND s.rel='.' WHERE r.id NOT GLOB 'data-*' ORDER BY r.name,r.id`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Root{}
	for rows.Next() {
		var r Root
		if e = rows.Scan(&r.ID, &r.Name, &r.Path, &r.DataRoot, &r.DataPath, &r.Count, &r.Bytes, &r.SizeStatus); e != nil {
			return nil, e
		}
		r.Total, r.Free = diskSpace(r.Path)
		out = append(out, r)
	}
	return out, rows.Err()
}
func (a *App) openFile(f File) (*os.File, error) {
	if privateRel(f.Rel) || !fs.ValidPath(f.Rel) || !filepath.IsLocal(filepath.FromSlash(f.Rel)) {
		return nil, fail(403, "文件路径无效")
	}
	rt, e := a.root(f.Root)
	if e != nil {
		return nil, e
	}
	var base *os.Root
	if isArchive(rt.ID) {
		base, e = a.archiveBoundary(rt)
	} else {
		base, e = openBoundary(rt.Path)
	}
	if e != nil {
		return nil, e
	}
	defer base.Close()
	if e = plainPath(base, f.Rel); e != nil {
		return nil, e
	}
	return base.Open(filepath.FromSlash(f.Rel))
}
func plainPath(base *os.Root, rel string) error {
	for current := rel; current != "." && current != ""; current = path.Dir(current) {
		st, e := base.Lstat(filepath.FromSlash(current))
		if e != nil {
			return e
		}
		if st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return fail(403, "链接路径不可访问")
		}
	}
	return nil
}

var extKinds = map[string]string{".zip": "archives", ".7z": "archives", ".rar": "archives", ".tar": "archives", ".gz": "archives", ".go": "code", ".js": "code", ".ts": "code", ".py": "code", ".kt": "code", ".css": "code", ".html": "code", ".json": "code", ".yaml": "code", ".yml": "code", ".md": "documents", ".txt": "documents", ".docx": "documents", ".doc": "documents", ".xlsx": "documents", ".xls": "documents", ".pptx": "documents", ".csv": "documents", ".pdf": "documents", ".epub": "documents"}
var folders = map[string]string{"images": "Images", "videos": "Videos", "documents": "Documents", "audio": "Audio", "archives": "Archives", "code": "Code", "other": "Other"}

func classify(name string, head []byte) (string, string) {
	ext := strings.ToLower(filepath.Ext(name))
	mt := strings.Split(http.DetectContentType(head), ";")[0]
	// Only actual image signatures qualify for image embeddings.
	if len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP" {
		mt = "image/webp"
	}
	if len(head) >= 4 && (string(head[:4]) == "II\x2a\x00" || string(head[:4]) == "MM\x00\x2a") {
		mt = "image/tiff"
	}
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		switch string(head[8:12]) {
		case "avif", "avis":
			mt = "image/avif"
		case "heic", "heix", "mif1":
			mt = "image/heic"
		default:
			mt = "video/mp4"
		}
	}
	if strings.HasPrefix(mt, "image/") {
		return "images", mt
	}
	if strings.HasPrefix(mt, "audio/") {
		return "audio", mt
	}
	if strings.HasPrefix(mt, "video/") {
		return "videos", mt
	}
	if mt == "application/pdf" {
		return "documents", mt
	}
	if k := extKinds[ext]; k != "" {
		if m := mime.TypeByExtension(ext); m != "" {
			mt = strings.Split(m, ";")[0]
		}
		return k, mt
	}
	if m := mime.TypeByExtension(ext); m != "" {
		m = strings.Split(m, ";")[0]
		if strings.HasPrefix(m, "video/") {
			return "videos", m
		}
		if strings.HasPrefix(m, "audio/") {
			return "audio", m
		}
	}
	if mt == "text/plain" && (ext == "" || ext == ".log") {
		return "documents", mt
	}
	return "other", mt
}

const upsert = `INSERT INTO files(id,root,rel,parent,name,size,kind,mime,mtime,created,hash,source,stamp) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET size=excluded.size,kind=excluded.kind,mime=excluded.mime,mtime=excluded.mtime,hash=excluded.hash,stamp=excluded.stamp,source=CASE WHEN excluded.source='upload' THEN 'upload' ELSE files.source END`

func storeFile(tx *sql.Tx, f File, stamp int64) error {
	_, e := tx.Exec(upsert, f.ID, f.Root, f.Rel, f.Parent, f.Name, f.Size, f.Kind, f.Mime, f.Mtime, f.Created, f.Hash, f.Source, stamp)
	if e == nil && f.Kind == "images" {
		_, e = tx.Exec("INSERT INTO photo_meta VALUES(?,?,?) ON CONFLICT(file_id) DO UPDATE SET taken=excluded.taken,camera=excluded.camera", f.ID, f.Taken, f.Camera)
	}
	return e
}
func describe(base *os.Root, root, rel string, st fs.FileInfo) (File, error) {
	f := File{ID: fid(root, rel), Root: root, Rel: rel, Parent: path.Dir(rel), Name: path.Base(rel), Size: st.Size(), Mtime: st.ModTime().UnixMilli(), Created: birthTime(st), Source: "indexed"}
	if st.IsDir() {
		f.Kind = "folder"
		f.Mime = "inode/directory"
		f.Size = 0
		return f, nil
	}
	fp, e := base.Open(filepath.FromSlash(rel))
	if e != nil {
		return f, e
	}
	defer fp.Close()
	head := make([]byte, 512)
	n, e := io.ReadFull(fp, head)
	if e != nil && e != io.EOF && e != io.ErrUnexpectedEOF {
		return f, e
	}
	f.Kind, f.Mime = classify(f.Name, head[:n])
	h := sha256.New()
	h.Write(head[:n])
	if _, e = io.Copy(h, fp); e != nil {
		return f, e
	}
	f.Hash = hex.EncodeToString(h.Sum(nil))
	if f.Kind == "images" {
		f.Taken, f.Camera = photoMeta(fp)
	}
	return f, nil
}

// Build metadata off the request path. Reuse unchanged hashes during reconciliation.
func (a *App) scan(rt Root) error {
	if !isArchive(rt.ID) {
		return a.measureMount(a.ctx, rt, nil)
	}
	return a.scanTree(rt, ".")
}
func (a *App) scanTree(rt Root, sub string) error {
	if !isArchive(rt.ID) {
		return a.measureMount(a.ctx, rt, []string{sub})
	}
	a.fsMu.Lock()
	defer a.fsMu.Unlock()
	base, e := a.archiveBoundary(rt)
	if e != nil {
		return e
	}
	defer base.Close()
	if _, e = a.root(rt.ID); e != nil {
		return e
	}
	stamp := time.Now().UnixNano()
	sizes := map[string]int64{}
	seen := []File{}
	safe := plainPath(base, sub)
	if safe != nil && !errors.Is(safe, os.ErrNotExist) {
		var he httpError
		if !errors.As(safe, &he) {
			return safe
		}
	}
	if safe == nil {
		e = fs.WalkDir(base.FS(), sub, func(rel string, d fs.DirEntry, walkErr error) error {
			if a.ctx.Err() != nil {
				return a.ctx.Err()
			}
			if walkErr != nil {
				return walkErr
			}
			if privateRel(rel) {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.IsDir() && a.watch != nil {
				a.watch.Add(filepath.Join(rt.Path, filepath.FromSlash(rel)))
			}
			if rel == "." {
				return nil
			}
			st, err := d.Info()
			if err != nil {
				return err
			}
			if !st.IsDir() && !st.Mode().IsRegular() {
				return nil
			}
			f, err := a.indexedFile(fid(rt.ID, rel))
			if err != nil || st.IsDir() || f.Size != st.Size() || f.Mtime != st.ModTime().UnixMilli() {
				f, err = describe(base, rt.ID, rel, st)
				if err != nil {
					return err
				}
				if f.Hash != "" {
					var archived bool
					if err = a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM archive a JOIN archive_hash h ON h.id=a.id WHERE a.file_id=? AND a.root=? AND a.undone=0 AND h.hash=?)", f.ID, f.Root, f.Hash).Scan(&archived); err != nil {
						return err
					}
					if archived {
						f.Source = "upload"
					}
				}
			}
			if !st.IsDir() {
				for p := path.Dir(rel); p != "."; p = path.Dir(p) {
					sizes[p] += f.Size
				}
			}
			seen = append(seen, f)
			return nil
		})
	}
	if e != nil {
		return e
	}
	tx, e := a.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	for _, f := range seen {
		if f.Kind == "folder" {
			f.Size = sizes[f.Rel]
		}
		if e = storeFile(tx, f, stamp); e != nil {
			return e
		}
	}
	if sub == "." {
		_, e = tx.Exec("DELETE FROM files WHERE root=? AND stamp!=?", rt.ID, stamp)
	} else {
		_, e = tx.Exec("DELETE FROM files WHERE root=? AND stamp!=? AND (rel=? OR substr(rel,1,length(?)+1)=?||'/')", rt.ID, stamp, sub, sub, sub)
	}
	if e != nil {
		return e
	}
	for parent := path.Dir(sub); parent != "."; parent = path.Dir(parent) {
		if e = plainPath(base, parent); e != nil {
			if errors.Is(e, os.ErrNotExist) {
				continue
			}
			break
		}
		st, err := base.Stat(parent)
		if err != nil {
			return err
		}
		if !st.IsDir() {
			continue
		}
		f, err := describe(base, rt.ID, parent, st)
		if err != nil {
			return err
		}
		if err = tx.QueryRow("SELECT coalesce(sum(size),0) FROM files WHERE root=? AND parent=?", rt.ID, parent).Scan(&f.Size); err != nil {
			return err
		}
		if err = storeFile(tx, f, stamp); err != nil {
			return err
		}
		if a.watch != nil {
			a.watch.Add(filepath.Join(rt.Path, filepath.FromSlash(parent)))
		}
	}
	if e = tx.Commit(); e == nil {
		a.events.emit("files")
		a.kickAI()
	}
	return e
}
func (a *App) schedule(id string) {
	select {
	case a.changes <- id:
	default:
	}
}
func (a *App) schedulePath(id, rel string) {
	if !isArchive(id) {
		a.mountChanged(id, rel)
		return
	}
	a.schedule(id + "\x00" + rel)
}
func (a *App) indexLoop() {
	changed := map[string]bool{}
	reconcile := func(id string) {
		rs, e := a.allRoots()
		if e != nil {
			return
		}
		for _, rt := range rs {
			if id == "" || rt.ID == id {
				if !isArchive(rt.ID) {
					a.startMount(rt)
					continue
				}
				if e = a.scan(rt); e != nil && !errors.Is(e, os.ErrNotExist) && a.ctx.Err() == nil {
					log.Print("index: ", e)
				}
			}
		}
	}
	reconcile("")
	var events <-chan fsnotify.Event
	var errs <-chan error
	if a.watch != nil {
		events = a.watch.Events
		errs = a.watch.Errors
	}
	pending := map[string]bool{}
	tick := time.NewTicker(550 * time.Millisecond)
	defer tick.Stop()
	full := time.NewTicker(15 * time.Minute)
	defer full.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-full.C:
			reconcile("")
		case id := <-a.changes:
			if root, rel, ok := strings.Cut(id, "\x00"); ok {
				if rt, err := a.root(root); err == nil {
					changed[filepath.Join(rt.Path, filepath.FromSlash(rel))] = true
				}
			} else {
				pending[id] = true
			}
		case _, ok := <-errs:
			if ok {
				pending[""] = true
			} else {
				errs = nil
			}
		case ev, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			if ev.Op == fsnotify.Chmod {
				continue
			}
			changed[ev.Name] = true
		case <-tick.C:
			if len(changed) > 0 {
				rs, _ := a.allRoots()
				for name := range changed {
					for _, rt := range rs {
						if !isArchive(rt.ID) || !within(rt.Path, name) || pending[""] || pending[rt.ID] {
							continue
						}
						rel, _ := filepath.Rel(rt.Path, name)
						rel = filepath.ToSlash(rel)
						if !privateRel(rel) {
							if err := a.scanTree(rt, rel); err != nil && a.ctx.Err() == nil {
								log.Print("incremental index: ", err)
							}
						}
						break
					}
					delete(changed, name)
				}
			}
			for id := range pending {
				reconcile(id)
				delete(pending, id)
			}
		}
	}
}
func (a *App) listFiles(where string, args []any, order string, limit, offset int) ([]File, error) {
	q := "SELECT " + fields + " FROM files WHERE " + where + " ORDER BY " + order + " LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	rows, e := a.db.Query(q, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []File{}
	for rows.Next() {
		f, e := readFile(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
func (a *App) files(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	if root := q.Get("root"); root != "" && !isArchive(root) {
		return a.browseMount(w, r, root)
	}
	where := []string{"root IN (" + archiveRoots + ")"}
	args := []any{}
	filter := func(col, v string) {
		if v != "" {
			where = append(where, col+"=?")
			args = append(args, v)
		}
	}
	kind := q.Get("kind")
	if strings.HasSuffix(r.URL.Path, "/photos") {
		kind = "images"
	}
	if strings.HasSuffix(r.URL.Path, "/videos") {
		kind = "videos"
	}
	filter("kind", kind)
	filter("root", q.Get("root"))
	filter("parent", q.Get("parent"))
	if s := q.Get("q"); s != "" {
		where = append(where, "instr(lower(name),lower(?))>0")
		args = append(args, s)
	}
	order := map[string]string{"name": "name COLLATE NOCASE", "size": "size DESC", "modified": "mtime DESC"}[q.Get("sort")]
	if order == "" {
		order = "mtime DESC"
	}
	if kind == "images" && order == "mtime DESC" {
		order = "coalesce((SELECT nullif(taken,0) FROM photo_meta WHERE file_id=files.id),mtime) DESC"
	}
	clause := strings.Join(where, " AND ")
	var count int
	if e := a.db.QueryRow("SELECT count(*) FROM files WHERE "+clause, args...).Scan(&count); e != nil {
		return e
	}
	out, e := a.listFiles(clause, args, "kind='folder' DESC,"+order+",id", intParam(q.Get("limit"), 120, 1, 500), intParam(q.Get("offset"), 0, 0, 100000000))
	if e != nil {
		return e
	}
	return reply(w, map[string]any{"files": out, "total": count})
}
func (a *App) storage(w http.ResponseWriter, r *http.Request) error {
	roots, e := a.roots()
	if e != nil {
		return e
	}
	return reply(w, roots)
}
func (a *App) addRoot(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		Name, Path string
		Authorized bool
	}
	if e := input(r, &b); e != nil {
		return e
	}
	if !b.Authorized || !filepath.IsAbs(b.Path) {
		return fail(400, "请明确授权一个绝对目录路径")
	}
	canon, e := filepath.EvalSymlinks(b.Path)
	if e != nil {
		return fail(400, "目录不存在或不可访问")
	}
	st, e := os.Stat(canon)
	if e != nil || !st.IsDir() {
		return fail(400, "请选择目录")
	}
	a.fsMu.Lock()
	defer a.fsMu.Unlock()
	rs, e := a.roots()
	if e != nil {
		return e
	}
	if within(canon, a.home) || within(a.home, canon) {
		return fail(400, "目录包含服务端私有数据")
	}
	for _, rt := range rs {
		if within(canon, rt.Path) || within(rt.Path, canon) {
			return fail(409, "此目录与已有托管范围重叠")
		}
	}
	if strings.TrimSpace(b.Name) == "" {
		b.Name = filepath.Base(canon)
	}
	rt, e := a.registerWorkspace(Root{Path: canon, Name: b.Name})
	if e != nil {
		return e
	}
	a.schedule(rt.ID)
	a.schedule(rt.DataRoot)
	a.events.emit("storage")
	return reply(w, map[string]string{"id": rt.ID, "dataRoot": rt.DataRoot, "dataPath": rt.DataPath})
}
func (a *App) removeRoot(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if strings.HasPrefix(id, archivePrefix) {
		return fail(400, "请从所属托管目录取消托管")
	}
	a.fsMu.Lock()
	defer a.fsMu.Unlock()
	rt, e := a.root(id)
	if e != nil {
		return e
	}
	var active bool
	if e = a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM uploads WHERE root=? AND status NOT IN ('completed','skipped'))", archiveID(id)).Scan(&active); e != nil {
		return e
	}
	if active {
		return fail(409, "此目录还有未完成的上传，请完成或取消这些任务后再取消托管")
	}
	tx, e := a.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if id == "data" {
		if _, e = tx.Exec("INSERT OR REPLACE INTO kv VALUES('legacy-detached','1')"); e != nil {
			return e
		}
	}
	if _, e = tx.Exec("DELETE FROM roots WHERE id IN (?,?)", id, archiveID(id)); e != nil {
		return e
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	a.stopMount(id)
	if a.watch != nil {
		for _, p := range a.watch.WatchList() {
			if within(rt.Path, p) {
				a.watch.Remove(p)
			}
		}
	}
	a.events.emit("storage")
	return reply(w, true)
}

type Count struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
	Bytes int64  `json:"bytes"`
}

func (a *App) overview(w http.ResponseWriter, r *http.Request) error {
	roots, e := a.roots()
	if e != nil {
		return e
	}
	rows, e := a.db.Query("SELECT kind,count(*),sum(size) FROM files WHERE root IN (" + archiveRoots + ") AND kind!='folder' GROUP BY kind")
	if e != nil {
		return e
	}
	counts := []Count{}
	for rows.Next() {
		var c Count
		if e = rows.Scan(&c.Kind, &c.Count, &c.Bytes); e != nil {
			rows.Close()
			return e
		}
		counts = append(counts, c)
	}
	rows.Close()
	recent, e := a.listFiles("root IN ("+archiveRoots+") AND kind!='folder'", nil, "mtime DESC,id", 8, 0)
	if e != nil {
		return e
	}
	photos, e := a.listFiles("root IN ("+archiveRoots+") AND kind='images'", nil, "mtime DESC,id", 4, 0)
	if e != nil {
		return e
	}
	sort.Slice(counts, func(i, j int) bool { return counts[i].Bytes > counts[j].Bytes })
	var username string
	if err := a.db.QueryRow("SELECT username FROM account WHERE id=1").Scan(&username); err != nil {
		return err
	}
	return reply(w, map[string]any{"roots": roots, "counts": counts, "recent": recent, "photos": photos, "started": a.start.UnixMilli(), "instance": a.instance, "username": username})
}
