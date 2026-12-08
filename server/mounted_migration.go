package main

import (
	"database/sql"
	"encoding/hex"
	"io/fs"
	"path"
)

// Older clients received one-way path IDs. Retain a short routing hint per ID grouped by
// directory, then discard the old per-file metadata and content hashes in the same transaction.
func migrateMountedFiles(db *sql.DB) error {
	var exists bool
	if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM files WHERE root NOT IN (SELECT id FROM archive_roots))").Scan(&exists); err != nil || !exists {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`INSERT OR REPLACE INTO old_mount_folders(root,parent,prefixes)
		SELECT root,parent,','||group_concat(substr(id,1,8),',')||',' FROM files WHERE root NOT IN (SELECT id FROM archive_roots) GROUP BY root,parent`); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM files WHERE root NOT IN (SELECT id FROM archive_roots)"); err != nil {
		return err
	}
	return tx.Commit()
}

// An old direct link only needs to enumerate names in candidate folders; new links encode their location.
func (a *App) oldMountedFile(id string) (File, error) {
	if len(id) != 32 {
		return File{}, sql.ErrNoRows
	}
	if _, err := hex.DecodeString(id); err != nil {
		return File{}, sql.ErrNoRows
	}
	rows, err := a.db.Query(`SELECT h.root,r.path,h.parent FROM old_mount_folders h JOIN roots r ON r.id=h.root
		WHERE instr(h.prefixes,?)>0`, ","+id[:8]+",")
	if err != nil {
		return File{}, err
	}
	type dir struct {
		root   Root
		parent string
	}
	var candidates []dir
	for rows.Next() {
		var d dir
		if err = rows.Scan(&d.root.ID, &d.root.Path, &d.parent); err != nil {
			rows.Close()
			return File{}, err
		}
		candidates = append(candidates, d)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return File{}, err
	}
	for _, d := range candidates {
		if !validMountedPath(d.parent) {
			continue
		}
		base, err := openBoundary(d.root.Path)
		if err != nil {
			continue
		}
		var entries []fs.DirEntry
		if err = plainPath(base, d.parent); err == nil {
			entries, err = fs.ReadDir(base.FS(), d.parent)
		}
		base.Close()
		if err != nil {
			continue
		}
		for _, entry := range entries {
			rel := path.Join(d.parent, entry.Name())
			if fid(d.root.ID, rel) == id {
				return a.mountedFile(mountedID(d.root.ID, rel))
			}
		}
	}
	return File{}, sql.ErrNoRows
}
