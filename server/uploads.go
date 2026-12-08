package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Upload struct {
	Root      string `json:"root"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Chunk     int64  `json:"chunkSize"`
	Policy    string `json:"conflict"`
	Expected  string `json:"expectedHash,omitempty"`
	Status    string `json:"status"`
	Created   int64  `json:"created"`
	Planned   string `json:"path,omitempty"`
	FileID    string `json:"fileId,omitempty"`
	Hash      string `json:"hash,omitempty"`
	Error     string `json:"error,omitempty"`
	Completed []int  `json:"completed"`
	Total     int    `json:"chunks"`
	Done      int64  `json:"done"`
}

const uploadFields = "id,name,size,chunk,policy,expected,status,created,planned,file_id,hash,error,root"

func readUpload(s scanner) (u Upload, e error) {
	e = s.Scan(&u.ID, &u.Name, &u.Size, &u.Chunk, &u.Policy, &u.Expected, &u.Status, &u.Created, &u.Planned, &u.FileID, &u.Hash, &u.Error, &u.Root)
	if e == nil {
		u.Total = int((u.Size + u.Chunk - 1) / u.Chunk)
		u.Completed = []int{}
	}
	return
}
func (a *App) upload(id string) (Upload, error) {
	u, e := readUpload(a.db.QueryRow("SELECT "+uploadFields+" FROM uploads WHERE id=?", id))
	if e != nil {
		return u, e
	}
	rows, e := a.db.Query("SELECT idx FROM chunks WHERE upload=? ORDER BY idx", id)
	if e != nil {
		return u, e
	}
	defer rows.Close()
	for rows.Next() {
		var i int
		if e = rows.Scan(&i); e != nil {
			return u, e
		}
		u.Completed = append(u.Completed, i)
		u.Done += u.length(i)
	}
	if u.Status == "completed" {
		u.Done = u.Size
	}
	return u, rows.Err()
}
func (u Upload) length(i int) int64 { return min(u.Chunk, u.Size-int64(i)*u.Chunk) }
func validHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, e := hex.DecodeString(s)
	return e == nil
}
func validPolicy(s string) bool { return s == "rename" || s == "skip" || s == "manual" }
func (a *App) uploadLock(id string) *sync.RWMutex {
	h := sha256.Sum256([]byte(id))
	return &a.locks[int(h[0])%len(a.locks)]
}
func (a *App) initUpload(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		Name           string
		Size           int64
		ChunkSize      int64
		Conflict, Hash string
		Root           string
	}
	if e := input(r, &b); e != nil {
		return e
	}
	s := a.settings()
	if !validName(b.Name) || b.Size < 0 || b.Size > 16<<40 {
		return fail(400, "文件名或大小无效")
	}
	if b.Hash != "" && !validHash(b.Hash) {
		return fail(400, "SHA-256 格式错误")
	}
	if b.ChunkSize == 0 {
		b.ChunkSize = int64(s.ChunkMB) << 20
	}
	if b.ChunkSize < 64<<10 || b.ChunkSize > 32<<20 {
		return fail(400, "分块大小范围为 64 KiB 到 32 MiB")
	}
	if (b.Size+b.ChunkSize-1)/b.ChunkSize > 1000000 {
		return fail(400, "分块数过多，请增加分块大小")
	}
	if b.Conflict == "" {
		b.Conflict = s.Conflict
	}
	if !validPolicy(b.Conflict) {
		return fail(400, "文件冲突策略无效")
	}
	id := randomID(16)
	a.fsMu.Lock()
	defer a.fsMu.Unlock()
	target, e := a.chooseArchive(b.Root)
	if e != nil {
		return e
	}
	parts, e := a.privateDir(target.ID, "Uploads")
	if e != nil {
		return e
	}
	defer parts.Close()
	if e := parts.Mkdir(id, 0700); e != nil {
		return e
	}
	_, e = a.db.Exec("INSERT INTO uploads(id,name,size,chunk,policy,expected,status,created,root) VALUES(?,?,?,?,?,?,'active',?,?)", id, b.Name, b.Size, b.ChunkSize, b.Conflict, strings.ToLower(b.Hash), time.Now().UnixMilli(), target.ID)
	if e != nil {
		parts.Remove(id)
		return e
	}
	u, e := a.upload(id)
	if e != nil {
		return e
	}
	a.events.emit("uploads")
	return reply(w, u)
}
func (a *App) uploadStatus(w http.ResponseWriter, r *http.Request) error {
	u, e := a.upload(r.PathValue("id"))
	if e != nil {
		return e
	}
	return reply(w, u)
}
func (a *App) chunk(w http.ResponseWriter, r *http.Request) (result error) {
	id := r.PathValue("id")
	i, e := strconv.Atoi(r.PathValue("index"))
	if e != nil {
		return fail(400, "分块序号无效")
	}
	hash := strings.ToLower(r.Header.Get("X-Chunk-SHA256"))
	if !validHash(hash) {
		return fail(400, "需要分块 SHA-256")
	}
	limit, ok := a.load.enter(a.settings().Connections)
	w.Header().Set("X-Aether-Connections", strconv.Itoa(limit))
	if !ok {
		w.Header().Set("Retry-After", "1")
		return fail(429, "服务器忙，请重试")
	}
	var received int64
	var flush time.Duration
	defer func() { a.load.leave(received, flush, result != nil) }()
	start := time.Now()
	l := a.uploadLock(id)
	l.RLock()
	defer l.RUnlock()
	u, e := readUpload(a.db.QueryRow("SELECT "+uploadFields+" FROM uploads WHERE id=?", id))
	if e != nil {
		return e
	}
	if u.Status != "active" {
		return fail(409, "任务当前不能接收分块")
	}
	if i < 0 || i >= u.Total {
		return fail(400, "分块序号越界")
	}
	var existing string
	e = a.db.QueryRow("SELECT hash FROM chunks WHERE upload=? AND idx=?", id, i).Scan(&existing)
	if e == nil {
		if existing != hash {
			return fail(409, "此分块已存在且校验值不同")
		}
		return reply(w, true)
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	parts, e := a.privateDir(u.Root, "Uploads")
	if e != nil {
		return e
	}
	defer parts.Close()
	if e = plainPath(parts, id); e != nil {
		return e
	}
	dir, e := parts.OpenRoot(id)
	if e != nil {
		return e
	}
	defer dir.Close()
	tmpName := "chunk-" + randomID(12)
	tmp, e := dir.OpenFile(tmpName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer dir.Remove(tmpName)
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(r.Body, u.length(i)+1))
	if e == nil {
		syncStart := time.Now()
		e = tmp.Sync()
		flush = time.Since(syncStart)
	}
	ce := tmp.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	if n != u.length(i) || hex.EncodeToString(h.Sum(nil)) != hash {
		return fail(422, "分块长度或校验值不匹配")
	}
	// Content-addressed payloads keep concurrent duplicate requests independent.
	dest := fmt.Sprintf("%d-%s.part", i, hash)
	if e = dir.Rename(tmpName, dest); e != nil {
		if _, se := dir.Stat(dest); se != nil {
			return e
		}
	}
	_, e = a.db.Exec("INSERT OR IGNORE INTO chunks VALUES(?,?,?)", id, i, hash)
	if e != nil {
		return e
	}
	if e = a.db.QueryRow("SELECT hash FROM chunks WHERE upload=? AND idx=?", id, i).Scan(&existing); e != nil {
		return e
	}
	if existing != hash {
		return fail(409, "并发分块存在冲突")
	}
	received = n
	a.events.send(map[string]any{"topic": "uploads", "id": id, "index": i, "bytes": n, "speed": int64(float64(n) / max(time.Since(start).Seconds(), 0.001)), "connections": limit})
	return reply(w, true)
}
func (a *App) uploadAction(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	l := a.uploadLock(id)
	l.Lock()
	defer l.Unlock()
	action := r.PathValue("action")
	var from, to string
	switch action {
	case "pause":
		from = "active"
		to = "paused"
	case "resume":
		from = "paused"
		to = "active"
	default:
		return fail(404, "未知操作")
	}
	if _, e := a.db.Exec("UPDATE uploads SET status=? WHERE id=? AND status=?", to, id, from); e != nil {
		return e
	}
	a.events.emit("uploads")
	return a.uploadStatus(w, r)
}
func (a *App) cancelUpload(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	l := a.uploadLock(id)
	l.Lock()
	defer l.Unlock()
	u, e := a.upload(id)
	if e != nil {
		return e
	}
	if u.Status == "publishing" {
		return fail(409, "归档正在恢复，请先完成归档")
	}
	if _, e = a.db.Exec("DELETE FROM uploads WHERE id=?", id); e != nil {
		return e
	}
	if parts, err := a.privateDir(u.Root, "Uploads"); err == nil {
		parts.RemoveAll(u.ID)
		parts.Close()
	}
	a.events.emit("uploads")
	return reply(w, true)
}
func (a *App) tasks(w http.ResponseWriter, r *http.Request) error {
	rows, e := a.db.Query("SELECT id FROM uploads ORDER BY created DESC")
	if e != nil {
		return e
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return e
		}
		ids = append(ids, id)
	}
	rows.Close()
	out := []Upload{}
	for _, id := range ids {
		u, e := a.upload(id)
		if e == nil {
			out = append(out, u)
		}
	}
	return reply(w, out)
}
func noClobber(base *os.Root, from, to string) error {
	// A hard link exposes all bytes at once and atomically rejects an existing name.
	return base.Link(filepath.FromSlash(from), filepath.FromSlash(to))
}
func ensureDir(base *os.Root, rel string) error {
	if rel == "." {
		return nil
	}
	if e := base.MkdirAll(filepath.FromSlash(rel), 0700); e != nil {
		return e
	}
	return plainPath(base, rel)
}
func freeName(base *os.Root, rel string) (string, error) {
	ext := path.Ext(rel)
	stem := strings.TrimSuffix(rel, ext)
	for n := 0; n < 10000; n++ {
		candidate := rel
		if n > 0 {
			candidate = fmt.Sprintf("%s (%d)%s", stem, n, ext)
		}
		_, e := base.Lstat(filepath.FromSlash(candidate))
		if errors.Is(e, os.ErrNotExist) {
			return candidate, nil
		}
		if e != nil {
			return "", e
		}
	}
	return "", fail(409, "同名文件过多")
}
func (a *App) complete(w http.ResponseWriter, r *http.Request) error {
	var choice struct{ Conflict string }
	if r.ContentLength > 0 {
		if e := input(r, &choice); e != nil {
			return e
		}
	}
	if e := a.publish(r.PathValue("id"), choice.Conflict); e != nil {
		return e
	}
	return a.uploadStatus(w, r)
}
func (a *App) publish(id, policy string) error {
	l := a.uploadLock(id)
	l.Lock()
	defer l.Unlock()
	u, e := a.upload(id)
	if e != nil {
		return e
	}
	if policy != "" {
		if !validPolicy(policy) {
			return fail(400, "冲突策略无效")
		}
		u.Policy = policy
	}
	if u.Status == "completed" || u.Status == "skipped" {
		return nil
	}
	if u.Status == "paused" {
		return fail(409, "任务已暂停")
	}
	if len(u.Completed) != u.Total {
		return fail(409, "还有分块未完成")
	}
	target, e := a.chooseArchive(u.Root)
	if e != nil {
		return e
	}
	parts, e := a.privateDir(u.Root, "Uploads")
	if e != nil {
		return e
	}
	defer parts.Close()
	var base *os.Root
	prefix := "Data/"
	stage := "Uploads/" + id + "/merged.part"
	if u.Root == "data" {
		prefix = ""
		stage = ".aether-staging/" + id
		base, e = a.archiveBoundary(target)
	} else {
		base, e = a.privateDir(u.Root, ".")
	}
	if e != nil {
		return e
	}
	defer base.Close()
	if u.Root == "data" {
		if e = ensureDir(base, ".aether-staging"); e != nil {
			return e
		}
	} else {
		if e = plainPath(base, "Data"); e != nil {
			return e
		}
		if e = plainPath(base, "Uploads/"+id); e != nil {
			return e
		}
	}
	if e = plainPath(base, stage); e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	if u.Status != "publishing" {
		out, e := base.OpenFile(stage, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		h := sha256.New()
		err := func() error {
			defer out.Close()
			for _, i := range u.Completed {
				var digest string
				if e := a.db.QueryRow("SELECT hash FROM chunks WHERE upload=? AND idx=?", id, i).Scan(&digest); e != nil {
					return e
				}
				part := path.Join(id, fmt.Sprintf("%d-%s.part", i, digest))
				if e := plainPath(parts, part); e != nil {
					return e
				}
				fp, e := parts.Open(filepath.FromSlash(part))
				if e != nil {
					return e
				}
				verify := sha256.New()
				n, e := io.Copy(io.MultiWriter(out, h, verify), fp)
				fp.Close()
				if e != nil {
					return e
				}
				if n != u.length(i) || hex.EncodeToString(verify.Sum(nil)) != digest {
					a.db.Exec("DELETE FROM chunks WHERE upload=? AND idx=?", id, i)
					return fail(422, "分块损坏，请重新发送")
				}
			}
			return out.Sync()
		}()
		if err != nil {
			base.Remove(stage)
			return err
		}
		u.Hash = hex.EncodeToString(h.Sum(nil))
		if u.Expected != "" && u.Expected != u.Hash {
			base.Remove(stage)
			return fail(422, "文件完整性校验失败")
		}
		fp, e := base.Open(stage)
		if e != nil {
			return e
		}
		head := make([]byte, 512)
		n, _ := fp.Read(head)
		fp.Close()
		kind, _ := classify(u.Name, head[:n])
		settings := a.settings()
		dir := folders[kind]
		if settings.MonthDirs {
			dir = path.Join(dir, time.Now().Format("2006/01"))
		}
		if e = ensureDir(base, prefix+dir); e != nil {
			return e
		}
		u.Planned = path.Join(dir, u.Name)
	}
	a.fsMu.Lock()
	defer a.fsMu.Unlock()
	for {
		dest := prefix + u.Planned
		if e = plainPath(base, path.Dir(dest)); e != nil {
			return e
		}
		if _, e = base.Lstat(dest); e == nil {
			if e = plainPath(base, dest); e != nil {
				return e
			}
			dst, err := base.Stat(dest)
			src, se := base.Stat(stage)
			if err == nil && se == nil && os.SameFile(src, dst) {
				break
			}
			if err == nil && errors.Is(se, os.ErrNotExist) && u.Status == "publishing" && dst.Size() == u.Size {
				file, openErr := base.Open(dest)
				if openErr != nil {
					return openErr
				}
				h := sha256.New()
				_, copyErr := io.Copy(h, file)
				file.Close()
				if copyErr == nil && hex.EncodeToString(h.Sum(nil)) == u.Hash {
					break
				}
				return fail(409, "归档恢复时文件已变更")
			}
			switch u.Policy {
			case "skip":
				base.Remove(stage)
				if _, e = a.db.Exec("UPDATE uploads SET status='skipped' WHERE id=?", id); e != nil {
					return e
				}
				parts.RemoveAll(id)
				a.events.emit("uploads")
				return nil
			case "manual":
				base.Remove(stage)
				a.db.Exec("UPDATE uploads SET status='conflict',error='同名文件需要处理' WHERE id=?", id)
				return fail(409, "同名文件需要选择重命名或跳过")
			default:
				name, err := freeName(base, dest)
				u.Planned, e = strings.TrimPrefix(name, prefix), err
				if e != nil {
					return e
				}
			}
		} else if !errors.Is(e, os.ErrNotExist) {
			return e
		}
		if _, e = a.db.Exec("UPDATE uploads SET status='publishing',planned=?,hash=?,policy=? WHERE id=?", u.Planned, u.Hash, u.Policy, id); e != nil {
			return e
		}
		e = noClobber(base, stage, prefix+u.Planned)
		if linkUnsupported(e) {
			e = moveUnique(base, stage, prefix+u.Planned)
		}
		if errors.Is(e, os.ErrExist) {
			continue
		}
		if e != nil {
			return e
		}
		break
	}
	st, e := base.Stat(prefix + u.Planned)
	if e != nil {
		return e
	}
	fp, e := base.Open(prefix + u.Planned)
	if e != nil {
		return e
	}
	head := make([]byte, 512)
	n, _ := fp.Read(head)
	kind, mt := classify(u.Name, head[:n])
	var taken int64
	var camera string
	if kind == "images" {
		taken, camera = photoMeta(fp)
	}
	fp.Close()
	now := time.Now().UnixMilli()
	f := File{ID: fid(u.Root, u.Planned), Root: u.Root, Rel: u.Planned, Parent: path.Dir(u.Planned), Name: path.Base(u.Planned), Size: st.Size(), Kind: kind, Mime: mt, Mtime: st.ModTime().UnixMilli(), Created: birthTime(st), Hash: u.Hash, Source: "upload"}
	f.Taken, f.Camera = taken, camera
	tx, e := a.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = storeFile(tx, f, time.Now().UnixNano()); e != nil {
		return e
	}
	if _, e = tx.Exec("UPDATE uploads SET status='completed',file_id=?,error='' WHERE id=?", f.ID, id); e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT OR IGNORE INTO archive(id,file_id,name,rel,created,root) VALUES(?,?,?,?,?,?)", id, f.ID, u.Name, u.Planned, now, u.Root); e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT OR REPLACE INTO archive_hash VALUES(?,?)", id, u.Hash); e != nil {
		return e
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	base.Remove(stage)
	parts.RemoveAll(id)
	a.events.emit("uploads")
	a.events.emit("files")
	a.schedulePath(u.Root, u.Planned)
	select {
	case a.thumbSignal <- struct{}{}:
	default:
	}
	a.kickAI()
	return nil
}
