package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fixture struct {
	a      *App
	server *httptest.Server
	cookie *http.Cookie
	home   string
	t      *testing.T
}

const testUsername = "fixture-user"
const testPassword = "fixture-password"

func configureTestAccount(t *testing.T) {
	t.Helper()
	t.Setenv("AETHER_INITIAL_USERNAME", testUsername)
	t.Setenv("AETHER_INITIAL_PASSWORD", testPassword)
}

func startFixture(t *testing.T, home string) *fixture {
	t.Helper()
	configureTestAccount(t)
	a, e := newApp(home, filepath.Join(home, "Data"), "")
	if e != nil {
		t.Fatal(e)
	}
	return authenticatedFixture(t, home, a)
}
func authenticatedFixture(t *testing.T, home string, a *App) *fixture {
	t.Helper()
	f := &fixture{a: a, server: httptest.NewServer(a.handler()), home: home, t: t}
	res, err := http.Post(f.server.URL+"/api/v1/auth", "application/json", bytes.NewBufferString(fmt.Sprintf(`{"username":%q,"password":%q}`, testUsername, testPassword)))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || len(res.Cookies()) != 1 {
		t.Fatalf("fixture login %d", res.StatusCode)
	}
	f.cookie = res.Cookies()[0]
	return f
}
func (f *fixture) close() { f.server.Close(); f.a.close() }
func (f *fixture) call(method, path string, body []byte, headers map[string]string, auth bool) (int, []byte) {
	f.t.Helper()
	req, e := http.NewRequest(method, f.server.URL+"/api/v1/"+path, bytes.NewReader(body))
	if e != nil {
		f.t.Fatal(e)
	}
	if auth {
		req.AddCookie(f.cookie)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, e := http.DefaultClient.Do(req)
	if e != nil {
		f.t.Fatal(e)
	}
	defer res.Body.Close()
	data, e := io.ReadAll(res.Body)
	if e != nil {
		f.t.Fatal(e)
	}
	return res.StatusCode, data
}
func (f *fixture) json(method, path string, v any, want int) []byte {
	f.t.Helper()
	var data []byte
	if v != nil {
		data, _ = json.Marshal(v)
	}
	code, b := f.call(method, path, data, nil, true)
	if code != want {
		f.t.Fatalf("%s %s = %d: %s", method, path, code, b)
	}
	return b
}
func as[T any](t *testing.T, b []byte) T {
	t.Helper()
	var v T
	if e := json.Unmarshal(b, &v); e != nil {
		t.Fatal(e)
	}
	return v
}
func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func (f *fixture) init(name string, b []byte, policy string) Upload {
	return as[Upload](f.t, f.json("POST", "uploads/init", map[string]any{"name": name, "root": "data", "size": len(b), "chunkSize": 65536, "hash": digest(b), "conflict": policy}, 200))
}
func (f *fixture) part(u Upload, i int, b []byte) int {
	code, _ := f.call("PUT", fmt.Sprintf("uploads/%s/chunks/%d", u.ID, i), b, map[string]string{"X-Chunk-SHA256": digest(b)}, true)
	return code
}
func (f *fixture) finish(u Upload) Upload {
	return as[Upload](f.t, f.json("POST", "uploads/"+u.ID+"/complete", nil, 200))
}
func (f *fixture) scan() {
	f.t.Helper()
	rs, e := f.a.allRoots()
	if e != nil {
		f.t.Fatal(e)
	}
	for _, rt := range rs {
		if e = f.a.scan(rt); e != nil {
			f.t.Fatal(e)
		}
	}
}
func photoBytes() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 48, 37))
	img.Set(1, 2, color.RGBA{R: 238, A: 255})
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}
func TestTransferRestartIntegrityAndConflicts(t *testing.T) {
	home := t.TempDir()
	f := startFixture(t, home)
	b := make([]byte, 65536*5+786)
	for i := range b {
		b[i] = byte(i % 251)
	}
	if code, _ := f.call("GET", "files", nil, nil, false); code != 401 {
		t.Fatal("anonymous access")
	}
	u := f.init("archive.bin", b, "rename")
	second := f.init("other.bin", b, "rename")
	if code, _ := f.call("PUT", "uploads/"+u.ID+"/chunks/0", b[:65536], map[string]string{"X-Chunk-SHA256": digest([]byte("wrong"))}, true); code != 422 {
		t.Fatal("bad chunk accepted")
	}
	if f.part(u, 0, b[:65536]) != 200 {
		t.Fatal("first chunk")
	}
	f.json("POST", "uploads/"+u.ID+"/pause", nil, 200)
	if f.part(u, 1, b[65536:131072]) != 409 {
		t.Fatal("paused session accepted data")
	}
	f.json("POST", "uploads/"+u.ID+"/complete", nil, 409)
	children, _ := os.ReadDir(f.a.data)
	if len(children) != 0 {
		t.Fatal("incomplete upload exposed")
	}
	f.close()
	f = startFixture(t, home)
	defer f.close()
	recovered := as[Upload](t, f.json("GET", "uploads/"+u.ID+"/status", nil, 200))
	if recovered.Done != 65536 || len(recovered.Completed) != 1 || recovered.Status != "paused" {
		t.Fatal(recovered)
	}
	f.json("POST", "uploads/"+u.ID+"/resume", nil, 200)
	var wg sync.WaitGroup
	codes := make(chan int, 16)
	for i := 0; i < u.Total; i++ {
		for _, session := range []Upload{u, second} {
			wg.Add(1)
			go func(i int, s Upload) {
				defer wg.Done()
				part := b[i*65536 : min(len(b), (i+1)*65536)]
				for tries := 0; tries < 10; tries++ {
					code := f.part(s, i, part)
					if code != 429 {
						codes <- code
						return
					}
					time.Sleep(20 * time.Millisecond)
				}
				codes <- 429
			}(i, session)
		}
	}
	wg.Wait()
	close(codes)
	for code := range codes {
		if code != 200 {
			t.Fatal(code)
		}
	}
	v := f.finish(u)
	other := f.finish(second)
	if f.finish(u).FileID != v.FileID {
		t.Fatal("completion not idempotent")
	}
	for _, x := range []Upload{v, other} {
		got, e := os.ReadFile(filepath.Join(f.a.data, x.Planned))
		if e != nil || !bytes.Equal(got, b) {
			t.Fatal("file integrity", e)
		}
		if code, _ := f.call("GET", "downloads/"+x.FileID, nil, nil, false); code != 401 {
			t.Fatal("unprotected download")
		}
		s, data := f.call("GET", "downloads/"+x.FileID, nil, map[string]string{"Range": "bytes=65537-65609"}, true)
		if s != 206 || !bytes.Equal(data, b[65537:65610]) {
			t.Fatal("range mismatch")
		}
	}
	payload := []byte("new data")
	conflict := f.init("archive.bin", payload, "manual")
	f.part(conflict, 0, payload)
	f.json("POST", "uploads/"+conflict.ID+"/complete", nil, 409)
	renamed := as[Upload](t, f.json("POST", "uploads/"+conflict.ID+"/complete", map[string]string{"conflict": "rename"}, 200))
	if renamed.Planned == v.Planned {
		t.Fatal("original overwritten")
	}
	skipped := f.init("archive.bin", payload, "skip")
	f.part(skipped, 0, payload)
	if f.finish(skipped).Status != "skipped" {
		t.Fatal("not skipped")
	}
	before, _ := os.ReadFile(filepath.Join(f.a.data, v.Planned))
	if !bytes.Equal(before, b) {
		t.Fatal("collision replaced original")
	}
	f.json("DELETE", "files/"+v.FileID+"?confirm=true", nil, 200)
	logs := as[[]logItem](t, f.json("GET", "trash", nil, 200))
	if len(logs) != 1 {
		t.Fatal(logs)
	}
	f.json("POST", "trash/"+logs[0].ID+"/restore", nil, 200)
	f.scan()
	f.json("POST", "organizer/"+renamed.ID+"/undo", nil, 200)
	if data, e := os.ReadFile(filepath.Join(f.a.data, "Inbox", "archive.bin")); e != nil || !bytes.Equal(data, payload) {
		t.Fatal("undo failed", e)
	}
}
func TestDataOnlyEmbeddingAndExistingFiles(t *testing.T) {
	f := startFixture(t, t.TempDir())
	defer f.close()
	external := t.TempDir()
	photo := photoBytes()
	os.WriteFile(filepath.Join(external, "outside.png"), photo, 0600)
	f.json("POST", "storage", map[string]any{"path": external, "name": "SSD", "authorized": true}, 200)
	inside := filepath.Join(f.a.data, "Existing")
	os.Mkdir(inside, 0700)
	os.WriteFile(filepath.Join(inside, "original.png"), photo, 0600)
	os.WriteFile(filepath.Join(inside, "pretend.jpg"), []byte("ordinary text"), 0600)
	os.Symlink(external, filepath.Join(f.a.data, "link-out"))
	var images atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]string
		json.NewDecoder(r.Body).Decode(&b)
		if b["image"] != "" {
			images.Add(1)
		}
		json.NewEncoder(w).Encode(map[string]any{"embedding": []float32{1, 2, 3}})
	}))
	defer provider.Close()
	settings := defaults()
	settings.AI = true
	settings.Endpoint = provider.URL
	settings.Dimension = 3
	f.json("PUT", "settings", settings, 200)
	f.scan()
	u := f.init("received.png", photo, "rename")
	f.part(u, 0, photo)
	v := f.finish(u)
	if len(v.Planned) < 7 || v.Planned[:7] != "Images/" || filepath.Base(v.Planned) != "received.png" {
		t.Fatal("missing destination")
	}
	f.scan()
	f.a.wg.Add(1)
	go func() { defer f.a.wg.Done(); f.a.aiLoop() }()
	deadline := time.Now().Add(8 * time.Second)
	for {
		var n int
		f.a.db.QueryRow("SELECT count(*) FROM embeddings WHERE status='ready'").Scan(&n)
		if n == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("vector count %d", n)
		}
		time.Sleep(30 * time.Millisecond)
	}
	if images.Load() != 2 {
		t.Fatalf("unexpected provider calls %d", images.Load())
	}
	type searchHit struct {
		File  File
		Score float32
	}
	hits := as[[]searchHit](t, f.json("POST", "ai/search", map[string]string{"query": "测试图片"}, 200))
	if len(hits) != 2 {
		t.Fatal(hits)
	}
	for _, h := range hits {
		if h.File.Root != "data" || h.File.Kind != "images" {
			t.Fatal(h)
		}
	}
	var externalRoot string
	if err := f.a.db.QueryRow("SELECT id FROM roots WHERE path=?", external).Scan(&externalRoot); err != nil {
		t.Fatal(err)
	}
	f.json("POST", "ai/search", map[string]string{"fileId": mountedID(externalRoot, "outside.png")}, 403)
	for _, p := range []string{filepath.Join(external, "outside.png"), filepath.Join(inside, "original.png")} {
		if _, e := os.Stat(p); e != nil {
			t.Fatal("existing file moved", e)
		}
	}
	if e := os.Rename(filepath.Join(inside, "original.png"), filepath.Join(external, "moved.png")); e != nil {
		t.Fatal(e)
	}
	f.scan()
	hits = as[[]searchHit](t, f.json("POST", "ai/search", map[string]string{"query": "图片"}, 200))
	if len(hits) != 1 {
		t.Fatal("stale vector", hits)
	}
	settings.Provider = "remote"
	settings.Consent = false
	f.json("PUT", "settings", settings, 400)
	_, e := f.a.imageVector(context.Background(), settings, File{Root: "outside", Kind: "images"})
	if e == nil {
		t.Fatal("accepted external image")
	}
}
