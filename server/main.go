package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	_ "modernc.org/sqlite"
)

type App struct {
	db                        *sql.DB
	home, data, web, instance string
	ctx                       context.Context
	stop                      context.CancelFunc
	fsMu                      sync.Mutex
	locks                     [64]sync.RWMutex
	load                      transferLoad
	thumbnailSlots            chan struct{}
	thumbSignal               chan struct{}
	events                    *Hub
	changes                   chan string
	watch                     *fsnotify.Watcher
	mountMu                   sync.Mutex
	mountWorkers              map[string]*mountWorker
	passwordSlots             chan struct{}
	start                     time.Time
	aiMu                      sync.Mutex
	aiSpeed                   float64
	aiSignal                  chan struct{}
	wg                        sync.WaitGroup
}

const schema = `
PRAGMA journal_mode=WAL;
PRAGMA busy_timeout=10000;
PRAGMA foreign_keys=ON;
CREATE TABLE IF NOT EXISTS roots(id TEXT PRIMARY KEY,name TEXT NOT NULL,path TEXT UNIQUE NOT NULL);
CREATE VIEW IF NOT EXISTS archive_roots AS SELECT id FROM roots WHERE id='data' OR id GLOB 'data-*';
CREATE TABLE IF NOT EXISTS files(id TEXT PRIMARY KEY,root TEXT REFERENCES roots(id) ON DELETE CASCADE,rel TEXT,parent TEXT,name TEXT,
 size INTEGER,kind TEXT,mime TEXT,mtime INTEGER,created INTEGER,hash TEXT DEFAULT '',source TEXT DEFAULT 'indexed',stamp INTEGER,UNIQUE(root,rel));
CREATE INDEX IF NOT EXISTS children ON files(root,parent);
CREATE INDEX IF NOT EXISTS recent ON files(kind,mtime);
CREATE TABLE IF NOT EXISTS folder_sizes(root TEXT REFERENCES roots(id) ON DELETE CASCADE,rel TEXT,parent TEXT,bytes INTEGER,files INTEGER,partial INTEGER,stamp INTEGER,PRIMARY KEY(root,rel));
CREATE INDEX IF NOT EXISTS sizes_by_parent ON folder_sizes(root,parent);
CREATE TABLE IF NOT EXISTS old_mount_folders(root TEXT REFERENCES roots(id) ON DELETE CASCADE,parent TEXT,prefixes TEXT,PRIMARY KEY(root,parent));
CREATE TABLE IF NOT EXISTS photo_meta(file_id TEXT PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,taken INTEGER,camera TEXT);
CREATE TABLE IF NOT EXISTS thumbnails(file_id TEXT PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,stamp INTEGER,status TEXT);
CREATE TABLE IF NOT EXISTS uploads(id TEXT PRIMARY KEY,name TEXT,size INTEGER,chunk INTEGER,policy TEXT,expected TEXT,status TEXT,created INTEGER,planned TEXT DEFAULT '',file_id TEXT DEFAULT '',hash TEXT DEFAULT '',error TEXT DEFAULT '');
CREATE TABLE IF NOT EXISTS chunks(upload TEXT REFERENCES uploads(id) ON DELETE CASCADE,idx INTEGER,hash TEXT,PRIMARY KEY(upload,idx));
CREATE TABLE IF NOT EXISTS archive(id TEXT PRIMARY KEY,file_id TEXT,name TEXT,rel TEXT,created INTEGER,undone INTEGER DEFAULT 0);
CREATE TABLE IF NOT EXISTS archive_hash(id TEXT PRIMARY KEY REFERENCES archive(id),hash TEXT);
INSERT OR IGNORE INTO archive_hash SELECT a.id,u.hash FROM archive a JOIN uploads u ON a.id=u.id;
CREATE TABLE IF NOT EXISTS trash(id TEXT PRIMARY KEY,root TEXT,rel TEXT,name TEXT,created INTEGER);
CREATE TABLE IF NOT EXISTS kv(key TEXT PRIMARY KEY,value TEXT);
` + accountSchema + `
CREATE TABLE IF NOT EXISTS embeddings(file_id TEXT PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,stamp INTEGER,provider TEXT,status TEXT,vector BLOB,error TEXT DEFAULT '');
`

func newApp(home, data, web string) (*App, error) {
	var e error
	explicitData := data != ""
	home, e = filepath.Abs(home)
	if e != nil {
		return nil, e
	}
	if data == "" {
		data = filepath.Join(home, "Data")
	}
	data, e = filepath.Abs(data)
	if e != nil {
		return nil, e
	}
	if e = os.MkdirAll(home, 0700); e != nil {
		return nil, e
	}
	home, e = filepath.EvalSymlinks(home)
	if e != nil {
		return nil, e
	}
	if resolved, err := filepath.EvalSymlinks(data); err == nil {
		data = resolved
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if within(data, home) || within(filepath.Join(home, "uploads"), data) || within(filepath.Join(home, "thumbs"), data) {
		return nil, errors.New("Data 目录与服务端状态目录重叠")
	}
	db, e := sql.Open("sqlite", filepath.Join(home, "index.sqlite"))
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	if _, e = db.Exec(schema); e != nil {
		db.Close()
		return nil, e
	}
	for _, table := range []string{"uploads", "archive"} {
		var present bool
		if e = db.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info(?) WHERE name='root')", table).Scan(&present); e == nil && !present {
			_, e = db.Exec("ALTER TABLE " + table + " ADD COLUMN root TEXT NOT NULL DEFAULT 'data'")
		}
		if e != nil {
			db.Close()
			return nil, e
		}
	}
	if e = migrateMountedFiles(db); e != nil {
		db.Close()
		return nil, e
	}
	instance, e := initAccount(db, home)
	if e != nil {
		db.Close()
		return nil, e
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{db: db, home: home, data: data, web: web, instance: instance, passwordSlots: make(chan struct{}, 4), ctx: ctx, stop: cancel, events: newHub(), changes: make(chan string, 1024), aiSignal: make(chan struct{}, 1), start: time.Now()}
	a.thumbnailSlots = make(chan struct{}, 2)
	a.mountWorkers = make(map[string]*mountWorker)
	a.thumbSignal = make(chan struct{}, 1)
	e = a.initStorage(explicitData)
	if e != nil {
		db.Close()
		cancel()
		return nil, e
	}
	return a, nil
}
func (a *App) background() {
	a.watch, _ = fsnotify.NewWatcher()
	a.wg.Add(3)
	go func() { defer a.wg.Done(); a.recoverPublishing(); a.indexLoop() }()
	go func() { defer a.wg.Done(); a.aiLoop() }()
	go func() { defer a.wg.Done(); a.thumbnailLoop() }()
}
func (a *App) close() {
	a.stop()
	a.wg.Wait()
	if a.watch != nil {
		a.watch.Close()
	}
	a.db.Close()
}
func main() {
	home := flag.String("home", ".aether", "数据库、凭据与传输状态目录")
	data := flag.String("data", "", "兼容旧版独立 Data 路径；新托管目录使用各自的 Aether/Data")
	web := flag.String("web", "web/dist", "Web 客户端目录")
	addr := flag.String("listen", "127.0.0.1:8787", "回环或 Tailscale IP:port")
	setupOnly := flag.Bool("setup", false, "在本机初始化账号后退出，已有账号会保留")
	flag.Parse()
	if *setupOnly {
		if err := setupAccount(*home); err != nil {
			log.Fatal(err)
		}
		return
	}
	host, _, err := net.SplitHostPort(*addr)
	if err != nil {
		log.Fatal(err)
	}
	ip := net.ParseIP(host)
	_, tail4, _ := net.ParseCIDR("100.64.0.0/10")
	_, tail6, _ := net.ParseCIDR("fd7a:115c:a1e0::/48")
	if host != "localhost" && (ip == nil || (!ip.IsLoopback() && !tail4.Contains(ip) && !tail6.Contains(ip))) {
		log.Fatal("请选择 localhost 或 Tailscale 地址")
	}
	a, err := newApp(*home, *data, *web)
	if err != nil {
		log.Fatal(err)
	}
	defer a.close()
	_ = os.Unsetenv("AETHER_INITIAL_PASSWORD")
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	a.background()
	srv := &http.Server{Handler: a.handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 32 << 10}
	interrupt, done := signal.NotifyContext(context.Background(), os.Interrupt)
	defer done()
	go func() {
		<-interrupt.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(ctx)
	}()
	fmt.Printf("Aether NAS · http://%s\n", listener.Addr())
	if err = srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

type httpError struct {
	code int
	msg  string
}

func (e httpError) Error() string     { return e.msg }
func fail(code int, msg string) error { return httpError{code, msg} }

type endpoint func(http.ResponseWriter, *http.Request) error

func reply(w http.ResponseWriter, v any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	return json.NewEncoder(w).Encode(v)
}
func input(r *http.Request, v any) error {
	if e := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(v); e != nil {
		return fail(400, "请求格式错误")
	}
	return nil
}
func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, e := url.Parse(origin)
	return e == nil && strings.EqualFold(u.Host, r.Host) && (u.Scheme == "http" || u.Scheme == "https")
}
func (a *App) handler() http.Handler {
	mux := http.NewServeMux()
	add := func(pattern string, fn endpoint, public ...bool) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			var e error
			switch {
			case !sameOrigin(r):
				e = fail(403, "请求来源不匹配")
			case len(public) == 0 && !a.authorized(r):
				e = fail(401, "请先登录")
			default:
				e = fn(w, r)
			}
			if e != nil {
				code := 500
				msg := "操作失败，请检查服务端日志"
				var he httpError
				if errors.As(e, &he) {
					code = he.code
					msg = he.msg
				} else if errors.Is(e, sql.ErrNoRows) || errors.Is(e, os.ErrNotExist) {
					code = 404
					msg = "文件或任务已不存在"
				} else {
					log.Print(e)
				}
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(code)
				json.NewEncoder(w).Encode(map[string]string{"error": msg})
			}
		})
	}
	add("POST /api/v1/auth", a.login, true)
	add("DELETE /api/v1/auth", a.logout)
	add("PUT /api/v1/account/password", a.changePassword)
	add("GET /api/v1/speedtest", speedSample)
	add("GET /api/v1/overview", a.overview)
	add("GET /api/v1/storage", a.storage)
	add("POST /api/v1/storage", a.addRoot)
	add("DELETE /api/v1/storage/{id}", a.removeRoot)
	add("GET /api/v1/files", a.files)
	add("GET /api/v1/photos", a.files)
	add("GET /api/v1/videos", a.files)
	add("GET /api/v1/files/{id}", a.fileDetail)
	add("GET /api/v1/files/{id}/preview", a.content)
	add("GET /api/v1/files/{id}/thumbnail", a.thumbnail)
	add("GET /api/v1/downloads/{id}", a.content)
	add("DELETE /api/v1/files/{id}", a.trashFile)
	add("GET /api/v1/trash", a.listTrash)
	add("POST /api/v1/trash/{id}/restore", a.restore)
	add("GET /api/v1/organizer", a.archives)
	add("POST /api/v1/organizer/{id}/undo", a.undo)
	add("POST /api/v1/uploads/init", a.initUpload)
	add("PUT /api/v1/uploads/{id}/chunks/{index}", a.chunk)
	add("GET /api/v1/uploads/{id}/status", a.uploadStatus)
	add("POST /api/v1/uploads/{id}/complete", a.complete)
	add("POST /api/v1/uploads/{id}/{action}", a.uploadAction)
	add("DELETE /api/v1/uploads/{id}", a.cancelUpload)
	add("GET /api/v1/tasks", a.tasks)
	add("GET /api/v1/settings", a.settingsAPI)
	add("PUT /api/v1/settings", a.settingsAPI)
	add("GET /api/v1/ai/index", a.aiStatus)
	add("POST /api/v1/ai/index", a.aiControl)
	add("POST /api/v1/ai/search", a.aiSearch)
	add("GET /api/v1/events", a.serveEvents)
	mux.HandleFunc("GET /api/", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	assets := http.FileServer(http.Dir(a.web))
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		folder, oldSpeedPage := strings.CutSuffix(r.URL.Path, "/test.html")
		if r.URL.Path == "/cs.html" || (oldSpeedPage && strings.HasPrefix(folder, "/speed-") && !strings.Contains(folder[1:], "/")) {
			http.Redirect(w, r, "/#/speedtest", http.StatusFound)
			return
		}
		if a.web == "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:; media-src 'self' blob:; connect-src 'self'; font-src 'self'; frame-src 'self' blob:; frame-ancestors 'self'; object-src 'none'; base-uri 'none'")
		if r.URL.Path != "/" && filepath.Ext(r.URL.Path) == "" {
			http.ServeFile(w, r, filepath.Join(a.web, "index.html"))
			return
		}
		assets.ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(w, r)
	})
}
