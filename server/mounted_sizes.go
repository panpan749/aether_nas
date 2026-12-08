package main

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"time"
)

type folderSize struct {
	rel     string
	bytes   int64
	files   int64
	partial bool
}

func (a *App) childSizes(root, parent string) (map[string]folderSize, error) {
	rt, err := a.root(root)
	if err != nil {
		return nil, err
	}
	db, err := openSizeCache(rt)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return readChildSizes(db, root, parent)
}
func readChildSizes(db *sql.DB, root, parent string) (map[string]folderSize, error) {
	rows, err := db.Query("SELECT rel,bytes,files,partial FROM folder_sizes WHERE root=? AND parent=?", root, parent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := make(map[string]folderSize)
	for rows.Next() {
		var v folderSize
		if err := rows.Scan(&v.rel, &v.bytes, &v.files, &v.partial); err != nil {
			return nil, err
		}
		found[v.rel] = v
	}
	return found, rows.Err()
}

type sizeWalk struct {
	db        *sql.DB
	app       *App
	base      *os.Root
	root      string
	stamp     int64
	rows      []folderSize
	announced time.Time
}

func (s *sizeWalk) flush(ctx context.Context) error {
	if len(s.rows) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO folder_sizes(root,rel,parent,bytes,files,partial,stamp) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(root,rel) DO UPDATE SET bytes=excluded.bytes,files=excluded.files,partial=excluded.partial,stamp=excluded.stamp`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, v := range s.rows {
		parent := path.Dir(v.rel)
		if v.rel == "." {
			parent = ""
		}
		if _, err = stmt.ExecContext(ctx, s.root, v.rel, parent, v.bytes, v.files, v.partial, s.stamp); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	for _, v := range s.rows {
		if v.rel == "." {
			_, err = s.app.db.ExecContext(ctx, `INSERT INTO folder_sizes(root,rel,parent,bytes,files,partial,stamp) SELECT id,'.','',?,?,?,? FROM roots WHERE id=?
		ON CONFLICT(root,rel) DO UPDATE SET bytes=excluded.bytes,files=excluded.files,partial=excluded.partial,stamp=excluded.stamp`, v.bytes, v.files, v.partial, s.stamp, s.root)
			if err != nil {
				return err
			}
		}
	}
	s.rows = s.rows[:0]
	if time.Since(s.announced) > 3*time.Second {
		s.announced = time.Now()
		s.app.events.emit("storage")
	}
	return nil
}

// Only directory entries and file lengths are read. A completed subtree can be displayed while siblings are still being measured.
func (s *sizeWalk) directory(ctx context.Context, rel string, deep bool) (folderSize, error) {
	result := folderSize{rel: rel}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	entries, err := fs.ReadDir(s.base.FS(), rel)
	if err != nil {
		return result, err
	}
	var cached map[string]folderSize
	if !deep {
		cached, err = readChildSizes(s.db, s.root, rel)
		if err != nil {
			return result, err
		}
	}
	for _, entry := range entries {
		if err = ctx.Err(); err != nil {
			return result, err
		}
		child := path.Join(rel, entry.Name())
		if entry.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 || !validMountedPath(child) {
			continue
		}
		if entry.IsDir() {
			size, known := cached[child]
			if !known {
				size, err = s.directory(ctx, child, true)
				if err != nil {
					var pathErr *fs.PathError
					if !errors.As(err, &pathErr) {
						return result, err
					}
					if !errors.Is(err, os.ErrNotExist) {
						result.partial = true
						s.rows = append(s.rows, folderSize{rel: child, partial: true})
					}
					err = nil
					continue
				}
			}
			result.bytes += size.bytes
			result.files += size.files
			result.partial = result.partial || size.partial
			continue
		}
		info, statErr := entry.Info()
		if statErr != nil {
			if !errors.Is(statErr, os.ErrNotExist) {
				result.partial = true
			}
			continue
		}
		if info.Mode().IsRegular() {
			result.files++
			result.bytes += info.Size()
		}
	}
	s.rows = append(s.rows, result)
	if len(s.rows) >= 192 || (len(s.rows) > 0 && time.Since(s.announced) > 3*time.Second) {
		err = s.flush(ctx)
	}
	return result, err
}

func (a *App) measureMount(ctx context.Context, rt Root, changed []string) error {
	base, err := openBoundary(rt.Path)
	if err != nil {
		return err
	}
	defer base.Close()
	db, err := openSizeCache(rt)
	if err != nil {
		return err
	}
	defer db.Close()
	w := sizeWalk{app: a, db: db, base: base, root: rt.ID, stamp: time.Now().UnixNano(), announced: time.Now()}
	if len(changed) == 0 || (len(changed) == 1 && changed[0] == ".") {
		size, err := w.directory(ctx, ".", true)
		if err != nil {
			return err
		}
		if err = w.flush(ctx); err != nil {
			return err
		}
		if !size.partial {
			_, err = db.ExecContext(ctx, "DELETE FROM folder_sizes WHERE root=? AND stamp<?", rt.ID, w.stamp)
			if err == nil {
				_, err = a.db.ExecContext(ctx, "DELETE FROM folder_sizes WHERE root=? AND rel!='.'", rt.ID)
			}
		}
		return err
	}
	parents := map[string]bool{}
	for _, rel := range changed {
		if !validMountedPath(rel) {
			continue
		}
		p := path.Dir(rel)
		if err := plainPath(base, rel); err == nil {
			if st, e := base.Lstat(filepath.FromSlash(rel)); e == nil && st.IsDir() {
				p = rel
			}
		} else if errors.Is(err, os.ErrNotExist) {
			// The index stores only directories. Drop cached descendants of a removed or renamed folder.
			if _, err := db.ExecContext(ctx, "DELETE FROM folder_sizes WHERE root=? AND (rel=? OR (rel>=? AND rel<?))", rt.ID, rel, rel+"/", rel+"0"); err != nil {
				return err
			}
		}
		for ; !parents[p]; p = path.Dir(p) {
			parents[p] = true
		}
	}
	dirs := make([]string, 0, len(parents))
	for dir := range parents {
		dirs = append(dirs, dir)
	}
	sort.Slice(dirs, func(i, j int) bool {
		if dirs[i] == "." || dirs[j] == "." {
			return dirs[i] != "."
		}
		return len(dirs[i]) > len(dirs[j])
	})
	for _, dir := range dirs {
		if err := plainPath(base, dir); err != nil {
			continue
		}
		if _, err := w.directory(ctx, dir, false); err != nil {
			if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
				continue
			}
			return err
		}
		// Publish children before their parents reuse the cached totals.
		if err := w.flush(ctx); err != nil {
			return err
		}
	}
	return nil
}
