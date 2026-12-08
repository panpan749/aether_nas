package main

import (
	"context"
	"fmt"
	"github.com/rwcarlsen/goexif/exif"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func intParam(s string, d, min, max int) int {
	v, e := strconv.Atoi(s)
	if e != nil {
		return d
	}
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}
func (a *App) content(w http.ResponseWriter, r *http.Request) error {
	f, e := a.getFile(r.PathValue("id"))
	if e != nil {
		return e
	}
	if f.Kind == "folder" {
		return fail(400, "请选择文件")
	}
	fp, e := a.openFile(f)
	if e != nil {
		return e
	}
	defer fp.Close()
	mode := "attachment"
	mt := f.Mime
	if strings.HasSuffix(r.URL.Path, "/preview") {
		switch {
		case f.Kind == "images" && mt != "image/svg+xml", f.Kind == "videos", f.Kind == "audio", mt == "application/pdf":
			mode = "inline"
		case f.Kind == "code" || strings.HasPrefix(mt, "text/") || strings.HasSuffix(f.Name, ".md"):
			mode = "inline"
			mt = "text/plain; charset=utf-8"
		}
	}
	w.Header().Set("Content-Type", mt)
	w.Header().Set("Content-Disposition", mime.FormatMediaType(mode, map[string]string{"filename": f.Name}))
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; frame-ancestors 'self'")
	if f.Hash != "" {
		w.Header().Set("ETag", fmt.Sprintf("%q", f.Hash))
	} else if f.Source == "mounted" {
		if st, err := fp.Stat(); err == nil {
			w.Header().Set("ETag", fmt.Sprintf("\"stat-%x-%x\"", st.ModTime().UnixNano(), st.Size()))
			f.Mtime = st.ModTime().UnixMilli()
		}
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/downloads/") && r.Method == "GET" {
		counter := &downloadWriter{ResponseWriter: w, hub: a.events, id: f.ID, part: r.Header.Get("Range"), since: time.Now()}
		http.ServeContent(counter, r, f.Name, time.UnixMilli(f.Mtime), fp)
		if counter.done > 0 {
			counter.report("finished")
		}
	} else {
		http.ServeContent(w, r, f.Name, time.UnixMilli(f.Mtime), fp)
	}
	return nil
}

type downloadWriter struct {
	http.ResponseWriter
	hub        *Hub
	id, part   string
	since      time.Time
	done, last int64
}

func (d *downloadWriter) Write(b []byte) (int, error) {
	n, e := d.ResponseWriter.Write(b)
	d.done += int64(n)
	if time.Since(d.since) > 400*time.Millisecond {
		d.report("streaming")
	}
	return n, e
}
func (d *downloadWriter) report(state string) {
	now := time.Now()
	rate := float64(d.done-d.last) / max(now.Sub(d.since).Seconds(), 0.001)
	d.hub.send(map[string]any{"topic": "downloads", "fileId": d.id, "range": d.part, "done": d.done, "speed": int64(rate), "state": state})
	d.since = now
	d.last = d.done
}
func (a *App) fileDetail(w http.ResponseWriter, r *http.Request) error {
	f, e := a.getFile(r.PathValue("id"))
	if e != nil {
		return e
	}
	meta := map[string]string{}
	if f.Source == "mounted" && f.Kind == "images" {
		if fp, err := a.openFile(f); err == nil {
			f.Taken, f.Camera = photoMeta(fp)
			fp.Close()
		}
	}
	if f.Taken > 0 {
		meta["taken"] = time.UnixMilli(f.Taken).Format("2006-01-02 15:04:05")
	}
	if f.Camera != "" {
		meta["camera"] = f.Camera
	}
	versions := []File{}
	if f.Source == "upload" && isArchive(f.Root) {
		versions, e = a.listFiles("root=? AND parent=? AND source='upload' AND EXISTS (SELECT 1 FROM archive a JOIN archive_hash h ON h.id=a.id WHERE a.file_id=files.id AND h.hash=files.hash AND a.undone=0 AND a.name=(SELECT name FROM archive WHERE file_id=? AND undone=0 ORDER BY created DESC LIMIT 1))", []any{f.Root, f.Parent, f.ID}, "mtime DESC,id", 200, 0)
		if e != nil {
			return e
		}
	}
	thumb, ai := "", ""
	if f.Kind == "images" || f.Kind == "videos" {
		thumb = "pending"
		if f.Source == "mounted" {
			if cache, name, err := a.thumbCache(f); err == nil {
				if _, err = cache.Stat(name); err == nil {
					thumb = "ready"
				}
				cache.Close()
			}
		} else {
			a.db.QueryRow("SELECT status FROM thumbnails WHERE file_id=? AND stamp=?", f.ID, f.Mtime).Scan(&thumb)
		}
	}
	if isArchive(f.Root) && f.Kind == "images" {
		s := a.settings()
		if s.AI {
			ai = "pending"
			a.db.QueryRow("SELECT status FROM embeddings WHERE file_id=? AND stamp=? AND provider=?", f.ID, f.Mtime, s.key()).Scan(&ai)
		} else {
			ai = "disabled"
		}
	}
	return reply(w, map[string]any{"file": f, "exif": meta, "versions": versions, "thumbnailStatus": thumb, "aiStatus": ai})
}
func photoMeta(fp *os.File) (int64, string) {
	fp.Seek(0, 0)
	x, e := exif.Decode(io.LimitReader(fp, 8<<20))
	if e != nil {
		return 0, ""
	}
	var taken int64
	var camera string
	if t, e := x.DateTime(); e == nil {
		taken = t.UnixMilli()
	}
	if m, e := x.Get(exif.Model); e == nil {
		camera = strings.Trim(m.String(), "\"")
	}
	return taken, camera
}
func (a *App) thumbnail(w http.ResponseWriter, r *http.Request) error {
	f, e := a.getFile(r.PathValue("id"))
	if e != nil {
		return e
	}
	if f.Kind != "images" && f.Kind != "videos" {
		return fail(404, "无媒体缩略图")
	}
	cache, name, e := a.thumbCache(f)
	if e != nil {
		return e
	}
	defer cache.Close()
	out := filepath.Join(cache.Name(), name)
	if e = a.prepareThumb(r.Context(), f, out); e != nil {
		return e
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Content-Type", "image/jpeg")
	fp, e := cache.Open(name)
	if e != nil {
		return e
	}
	defer fp.Close()
	http.ServeContent(w, r, name, time.UnixMilli(f.Mtime), fp)
	return nil
}
func (a *App) thumbCache(f File) (*os.Root, string, error) {
	cache, e := a.privateDir(f.Root, "Cache/Thumbnails")
	if e != nil {
		return nil, "", e
	}
	name := fid(f.Root, f.Rel) + "-" + strconv.FormatInt(f.Mtime, 10) + "-v2.jpg"
	if e = plainPath(cache, name); e != nil && !os.IsNotExist(e) {
		cache.Close()
		return nil, "", e
	}
	return cache, name, nil
}

var rasterCoders = map[string]string{
	"image/jpeg": "JPEG", "image/png": "PNG", "image/gif": "GIF", "image/webp": "WEBP",
	"image/bmp": "BMP", "image/tiff": "TIFF", "image/avif": "AVIF", "image/heic": "HEIC",
}

func imageMagickPath() string {
	if exe, err := os.Executable(); err == nil {
		bundled := filepath.Join(filepath.Dir(exe), "imagemagick", "magick.exe")
		if info, err := os.Stat(bundled); err == nil && info.Mode().IsRegular() {
			return bundled
		}
	}
	path, _ := exec.LookPath("magick")
	return path
}

func renderPhotoThumbnail(ctx context.Context, mimeType string, src, dst *os.File) bool {
	// Select a raster decoder from the indexed signature. Both processes read the already-authorized file handle.
	if coder := rasterCoders[mimeType]; coder != "" {
		if magick := imageMagickPath(); magick != "" {
			limit, cancel := context.WithTimeout(ctx, 12*time.Second)
			cmd := exec.CommandContext(limit, magick, "-limit", "thread", "1",
				"-limit", "memory", "128MiB", "-limit", "map", "256MiB", "-limit", "disk", "128MiB",
				"-limit", "width", "24000", "-limit", "height", "24000", "-limit", "list-length", "32",
				coder+":-[0]", "-auto-orient", "-thumbnail", "520x520>", "-colorspace", "sRGB",
				"-strip", "-quality", "82", "JPEG:-")
			cmd.Stdin, cmd.Stdout = src, dst
			err := cmd.Run()
			cancel()
			if err == nil {
				return true
			}
			if _, err = src.Seek(0, io.SeekStart); err != nil {
				return false
			}
			if err = dst.Truncate(0); err != nil {
				return false
			}
			if _, err = dst.Seek(0, io.SeekStart); err != nil {
				return false
			}
		}
	}
	cfg, _, err := image.DecodeConfig(src)
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) >= 80000000 {
		return false
	}
	if _, err = src.Seek(0, io.SeekStart); err != nil {
		return false
	}
	img, _, err := image.Decode(src)
	if err != nil {
		return false
	}
	longest := max(cfg.Width, cfg.Height, 520)
	width, height := max(1, cfg.Width*520/longest), max(1, cfg.Height*520/longest)
	thumb := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.ApproxBiLinear.Scale(thumb, thumb.Bounds(), img, img.Bounds(), draw.Src, nil)
	return jpeg.Encode(dst, thumb, &jpeg.Options{Quality: 82}) == nil
}

func (a *App) prepareThumb(ctx context.Context, f File, out string) (result error) {
	defer func() {
		if ctx.Err() != nil || f.Source == "mounted" {
			return
		}
		status := "ready"
		if result != nil {
			status = "failed"
		}
		a.db.Exec("INSERT INTO thumbnails SELECT id,mtime,? FROM files WHERE id=? AND mtime=? ON CONFLICT(file_id) DO UPDATE SET stamp=excluded.stamp,status=excluded.status", status, f.ID, f.Mtime)
	}()
	fp, e := a.openFile(f)
	if e != nil {
		return e
	}
	defer fp.Close()
	if _, e = os.Stat(out); e != nil {
		select {
		case a.thumbnailSlots <- struct{}{}:
			defer func() { <-a.thumbnailSlots }()
		case <-ctx.Done():
			return ctx.Err()
		}
		if _, e = os.Stat(out); e == nil {
			return nil
		}
		temp, e := os.CreateTemp(filepath.Dir(out), "thumb-*.jpg")
		if e != nil {
			return e
		}
		defer os.Remove(temp.Name())
		good := f.Kind == "images" && renderPhotoThumbnail(ctx, f.Mime, fp, temp)
		temp.Close()
		if !good {
			fp.Seek(0, 0)
			ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-loglevel", "error", "-protocol_whitelist", "pipe", "-i", "pipe:0", "-frames:v", "1", "-vf", "scale=480:-2", "-y", temp.Name())
			cmd.Stdin = fp
			if e = cmd.Run(); e != nil {
				return fail(415, "此格式需要 FFmpeg 解码")
			}
		}
		if e = os.Rename(temp.Name(), out); e != nil {
			if _, exists := os.Stat(out); exists != nil {
				return e
			}
		}
	}
	return nil
}
func (a *App) thumbnailLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for a.ctx.Err() == nil {
		var id string
		err := a.db.QueryRow("SELECT f.id FROM files f LEFT JOIN thumbnails t ON t.file_id=f.id WHERE f.source='upload' AND f.kind IN ('images','videos') AND (t.file_id IS NULL OR t.stamp!=f.mtime) ORDER BY f.mtime DESC LIMIT 1").Scan(&id)
		if err == nil {
			if f, e := a.getFile(id); e == nil {
				if cache, name, e := a.thumbCache(f); e == nil {
					a.prepareThumb(a.ctx, f, filepath.Join(cache.Name(), name))
					cache.Close()
				} else {
					a.db.Exec("INSERT INTO thumbnails SELECT id,mtime,'failed' FROM files WHERE id=? ON CONFLICT(file_id) DO UPDATE SET status='failed',stamp=excluded.stamp", f.ID)
				}
				a.events.emit("thumbnails")
			}
			continue
		}
		select {
		case <-a.ctx.Done():
			return
		case <-a.thumbSignal:
		case <-ticker.C:
		}
	}
}
