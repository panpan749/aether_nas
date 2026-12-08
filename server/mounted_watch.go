package main

import (
	"context"
	"log"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/rjeczalik/notify"
)

type mountWorker struct {
	stop     context.CancelFunc
	changes  chan string
	overflow atomic.Bool
}

func (a *App) startMount(rt Root) {
	a.mountMu.Lock()
	defer a.mountMu.Unlock()
	if a.mountWorkers[rt.ID] != nil || a.ctx.Err() != nil {
		return
	}
	// A root may have been removed since reconciliation took its list snapshot.
	if _, err := a.root(rt.ID); err != nil {
		return
	}
	ctx, stop := context.WithCancel(a.ctx)
	worker := &mountWorker{stop: stop, changes: make(chan string, 128)}
	a.mountWorkers[rt.ID] = worker
	a.wg.Add(1)
	go func() { defer a.wg.Done(); a.watchMount(ctx, rt, worker) }()
}

func (a *App) stopMount(id string) {
	a.mountMu.Lock()
	defer a.mountMu.Unlock()
	if w := a.mountWorkers[id]; w != nil {
		w.stop()
		delete(a.mountWorkers, id)
	}
}

func (a *App) mountChanged(id, rel string) {
	a.mountMu.Lock()
	w := a.mountWorkers[id]
	a.mountMu.Unlock()
	if w != nil {
		select {
		case w.changes <- rel:
		default:
			w.overflow.Store(true)
		}
	}
}

// On Windows a recursive subscription uses one directory handle for the mounted tree.
func (a *App) watchMount(ctx context.Context, rt Root, w *mountWorker) {
	events := make(chan notify.EventInfo, 1024)
	watch := func() bool {
		return notify.Watch(filepath.Join(rt.Path, "..."), events, notify.Create, notify.Remove, notify.Rename, notify.Write) == nil
	}
	watching := watch()
	defer notify.Stop(events)
	tick := time.NewTicker(650 * time.Millisecond)
	defer tick.Stop()
	calibrate := time.NewTicker(time.Hour)
	defer calibrate.Stop()
	done := make(chan error, 1)
	launch := func(paths []string) { go func() { done <- a.measureMount(ctx, rt, paths) }() }
	busy := true
	full := false
	dirty := map[string]bool{}
	queue := func(rel string) {
		if !validMountedPath(rel) {
			return
		}
		if rel == "." || len(dirty) >= 1024 {
			full = true
			clear(dirty)
		}
		if !full {
			dirty[rel] = true
		}
	}
	launch(nil)
	for {
		select {
		case <-ctx.Done():
			if busy {
				<-done
			}
			return
		case ev := <-events:
			if ev != nil {
				if rel, err := filepath.Rel(rt.Path, ev.Path()); err == nil {
					queue(filepath.ToSlash(rel))
				}
			}
		case rel := <-w.changes:
			queue(rel)
		case <-calibrate.C:
			full = true
			if !watching {
				watching = watch()
			}
		case err := <-done:
			busy = false
			if err != nil && ctx.Err() == nil {
				log.Printf("directory sizes (%s): %v", rt.Name, err)
			}
			a.events.emit("storage")
		case <-tick.C:
			if w.overflow.Swap(false) {
				full = true
			}
			if busy || (!full && len(dirty) == 0) {
				continue
			}
			var paths []string
			if !full {
				paths = make([]string, 0, len(dirty))
				for p := range dirty {
					paths = append(paths, p)
				}
			}
			full = false
			clear(dirty)
			busy = true
			launch(paths)
		}
	}
}
