package main

import (
	"crypto/rand"
	"encoding/hex"
	"github.com/gorilla/websocket"
	"net/http"
	"sync"
	"time"
)

func randomID(n int) string {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}

type Hub struct {
	mu      sync.Mutex
	clients map[chan map[string]any]bool
}

func newHub() *Hub { return &Hub{clients: map[chan map[string]any]bool{}} }
func (h *Hub) emit(topic string) {
	h.send(map[string]any{"topic": topic})
}
func (h *Hub) send(event map[string]any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.clients {
		select {
		case ch <- event:
		default:
		}
	}
}
func (a *App) serveEvents(w http.ResponseWriter, r *http.Request) error {
	h := a.events
	up := websocket.Upgrader{CheckOrigin: sameOrigin}
	conn, e := up.Upgrade(w, r, nil)
	if e != nil {
		return nil
	}
	defer conn.Close()
	ch := make(chan map[string]any, 16)
	h.mu.Lock()
	h.clients[ch] = true
	h.mu.Unlock()
	defer func() { h.mu.Lock(); delete(h.clients, ch); h.mu.Unlock() }()
	done := make(chan bool)
	go func() {
		defer close(done)
		conn.SetReadLimit(2048)
		for {
			if _, _, e := conn.ReadMessage(); e != nil {
				return
			}
		}
	}()
	tick := time.NewTicker(25 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return nil
		case <-r.Context().Done():
			return nil
		case topic := <-ch:
			if !a.authorized(r) {
				return nil
			}
			conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if conn.WriteJSON(topic) != nil {
				return nil
			}
		case <-tick.C:
			if !a.authorized(r) {
				return nil
			}
			if conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
				return nil
			}
		}
	}
}
