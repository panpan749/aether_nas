package main

import (
	"database/sql"
	"encoding/hex"
	"errors"
	"io/fs"
	"log"
	"os"
)

func (a *App) recoverPublishing() {
	rows, e := a.db.Query("SELECT id FROM uploads WHERE status='publishing'")
	if e != nil {
		log.Print(e)
		return
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		if e = a.publish(id, ""); e != nil {
			log.Print("recover upload ", id, ": ", e)
		}
	}
	// Reclaim payloads left behind if the process exited after committing the index.
	roots, e := a.allRoots()
	if e != nil {
		return
	}
	for _, rt := range roots {
		if isArchive(rt.ID) {
			a.cleanFinishedParts(rt)
		}
	}
}
func (a *App) cleanFinishedParts(rt Root) {
	parts, e := a.privateDir(rt.ID, "Uploads")
	if e != nil {
		return
	}
	defer parts.Close()
	dirs, _ := fs.ReadDir(parts.FS(), ".")
	for _, d := range dirs {
		if !d.IsDir() || d.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 || len(d.Name()) != 32 {
			continue
		}
		if _, err := hex.DecodeString(d.Name()); err != nil {
			continue
		}
		var status string
		e = a.db.QueryRow("SELECT status FROM uploads WHERE id=? AND root=?", d.Name(), rt.ID).Scan(&status)
		if (rt.ID == "data" && errors.Is(e, sql.ErrNoRows)) || status == "completed" || status == "skipped" {
			parts.RemoveAll(d.Name())
			if rt.ID == "data" {
				if base, err := a.archiveBoundary(rt); err == nil {
					base.Remove(".aether-staging/" + d.Name())
					base.Close()
				}
			}
		}
	}
}
