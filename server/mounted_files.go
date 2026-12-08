package main

import (
	"encoding/base64"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Mounted entries carry their location so a saved link works after a restart without a per-file index.
func mountedID(root, rel string) string {
	return "m." + root + "." + base64.RawURLEncoding.EncodeToString([]byte(rel))
}

func validMountedPath(rel string) bool {
	first, _, _ := strings.Cut(rel, "/")
	return !strings.EqualFold(strings.TrimRight(first, ". "), "Aether") && fs.ValidPath(rel) && filepath.IsLocal(filepath.FromSlash(rel)) &&
		!strings.ContainsAny(rel, "\\:\x00") && !privateRel(rel)
}

func mountedEntry(rt Root, rel string, st fs.FileInfo) File {
	f := File{ID: mountedID(rt.ID, rel), Root: rt.ID, Rel: rel, Parent: path.Dir(rel),
		Name: path.Base(rel), Size: st.Size(), Mtime: st.ModTime().UnixMilli(), Created: birthTime(st), Source: "mounted"}
	if st.IsDir() {
		f.Kind, f.Mime, f.Size, f.SizeStatus = "folder", "inode/directory", 0, "pending"
		return f
	}
	ext := strings.ToLower(path.Ext(rel))
	f.Mime = strings.Split(mime.TypeByExtension(ext), ";")[0]
	if f.Mime == "" {
		f.Mime = "application/octet-stream"
	}
	f.Kind = extKinds[ext]
	if f.Kind == "" {
		switch strings.SplitN(f.Mime, "/", 2)[0] {
		case "image":
			f.Kind = "images"
		case "video":
			f.Kind = "videos"
		case "audio":
			f.Kind = "audio"
		case "text":
			f.Kind = "documents"
		default:
			f.Kind = "other"
		}
	}
	f.ETag = fmt.Sprintf("\"stat-%x-%x\"", st.ModTime().UnixNano(), st.Size())
	return f
}

func (a *App) mountedFile(id string) (File, error) {
	root, encoded, ok := strings.Cut(strings.TrimPrefix(id, "m."), ".")
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	rel := string(raw)
	if !ok || isArchive(root) || root == "" || err != nil || rel == "." || !validMountedPath(rel) {
		return File{}, fail(400, "无效的托管文件位置")
	}
	rt, err := a.root(root)
	if err != nil {
		return File{}, err
	}
	base, err := openBoundary(rt.Path)
	if err != nil {
		return File{}, err
	}
	defer base.Close()
	if err = plainPath(base, rel); err != nil {
		return File{}, err
	}
	st, err := base.Lstat(filepath.FromSlash(rel))
	if err != nil {
		return File{}, err
	}
	if !st.IsDir() && !st.Mode().IsRegular() {
		return File{}, fail(403, "此文件类型不可访问")
	}
	return mountedEntry(rt, rel, st), nil
}

func (a *App) browseMount(w http.ResponseWriter, r *http.Request, root string) error {
	q := r.URL.Query()
	parent := q.Get("parent")
	if parent == "" {
		parent = "."
	}
	rt, err := a.root(root)
	if err != nil {
		return err
	}
	if strings.EqualFold(parent, "Aether") {
		if _, err := a.root(archiveID(root)); err != nil {
			return err
		}
		f := a.workspaceFolder(rt, true)
		if (q.Get("kind") != "" && q.Get("kind") != "folder") || !strings.Contains("data", strings.ToLower(q.Get("q"))) {
			return reply(w, map[string]any{"total": 0, "files": []File{}})
		}
		if intParam(q.Get("offset"), 0, 0, 100000000) > 0 {
			return reply(w, map[string]any{"total": 1, "files": []File{}})
		}
		return reply(w, map[string]any{"total": 1, "files": []File{f}})
	}
	if parts := strings.SplitN(parent, "/", 3); len(parts) >= 2 && strings.EqualFold(parts[0], "Aether") && strings.EqualFold(parts[1], "Data") {
		rel := "."
		if len(parts) == 3 {
			rel = parts[2]
		}
		q.Set("root", archiveID(root))
		q.Set("parent", rel)
		request := r.Clone(r.Context())
		request.URL.RawQuery = q.Encode()
		return a.files(w, request)
	}
	if !validMountedPath(parent) {
		return fail(400, "无效的目录位置")
	}
	base, err := openBoundary(rt.Path)
	if err != nil {
		return err
	}
	defer base.Close()
	if err = plainPath(base, parent); err != nil {
		return err
	}
	entries, err := fs.ReadDir(base.FS(), parent)
	if os.IsPermission(err) {
		return fail(403, "Windows 未授权读取此目录")
	}
	if err != nil {
		return err
	}
	// Browsing uses live directory entries even when the optional size cache is unavailable.
	sizes, _ := a.childSizes(root, parent)
	filter := strings.ToLower(q.Get("q"))
	kindFilter := q.Get("kind")
	switch path.Base(r.URL.Path) {
	case "photos":
		kindFilter = "images"
	case "videos":
		kindFilter = "videos"
	}
	files := make([]File, 0, len(entries))
	if parent == "." && (kindFilter == "" || kindFilter == "folder") && strings.Contains("aether", filter) {
		if _, err := a.root(archiveID(root)); err == nil {
			files = append(files, a.workspaceFolder(rt, false))
		}
	}
	for _, entry := range entries {
		rel := path.Join(parent, entry.Name())
		if entry.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 || !validMountedPath(rel) ||
			!strings.Contains(strings.ToLower(entry.Name()), filter) {
			continue
		}
		st, err := entry.Info()
		if err != nil || (!st.IsDir() && !st.Mode().IsRegular()) {
			continue
		}
		f := mountedEntry(rt, rel, st)
		if kindFilter != "" && f.Kind != kindFilter {
			continue
		}
		if size, ok := sizes[rel]; st.IsDir() && ok {
			f.Size = size.bytes
			f.SizeStatus = "ready"
			if size.partial {
				f.SizeStatus = "partial"
			}
		}
		files = append(files, f)
	}
	order := q.Get("sort")
	sort.Slice(files, func(i, j int) bool {
		x, y := files[i], files[j]
		if (x.Kind == "folder") != (y.Kind == "folder") {
			return x.Kind == "folder"
		}
		switch order {
		case "size":
			if (x.SizeStatus == "pending") != (y.SizeStatus == "pending") {
				return y.SizeStatus == "pending"
			}
			if x.Size != y.Size {
				return x.Size > y.Size
			}
		case "name":
		default:
			if x.Mtime != y.Mtime {
				return x.Mtime > y.Mtime
			}
		}
		if x.Name == y.Name {
			return x.ID < y.ID
		}
		lowerX, lowerY := strings.ToLower(x.Name), strings.ToLower(y.Name)
		if lowerX == lowerY {
			return x.Name < y.Name
		}
		return lowerX < lowerY
	})
	start := min(len(files), intParam(q.Get("offset"), 0, 0, 100000000))
	end := min(len(files), start+intParam(q.Get("limit"), 120, 1, 500))
	return reply(w, map[string]any{"files": files[start:end], "total": len(files)})
}

func (a *App) workspaceFolder(rt Root, data bool) File {
	f := File{Root: rt.ID, Name: "Aether", Rel: "Aether", Parent: ".", Kind: "folder", Mime: "inode/directory", Source: "workspace", SizeStatus: "ready"}
	dir := "."
	if data {
		dir = "Data"
		f.Name = "Data"
		f.Root = archiveID(rt.ID)
		f.Rel = "."
	}
	if work, err := checkedWork(rt); err == nil {
		if st, err := work.Lstat(dir); err == nil {
			f.Mtime, f.Created = st.ModTime().UnixMilli(), birthTime(st)
		}
		work.Close()
	}
	f.ID = fid(f.Root, f.Rel)
	a.db.QueryRow("SELECT coalesce(sum(size),0) FROM files WHERE root=? AND kind!='folder'", archiveID(rt.ID)).Scan(&f.Size)
	return f
}
