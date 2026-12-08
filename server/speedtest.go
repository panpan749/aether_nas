package main

import (
	"bytes"
	"crypto/rand"
	"net/http"
	"sync"
	"time"
)

// A single incompressible sample is shared by all readers; each has its own offset.
var speedPayload = sync.OnceValue(func() []byte {
	b := make([]byte, 6<<20)
	rand.Read(b)
	return b
})

func speedSample(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "private, no-store, no-transform")
	http.ServeContent(w, r, "speedtest.bin", time.Time{}, bytes.NewReader(speedPayload()))
	return nil
}
