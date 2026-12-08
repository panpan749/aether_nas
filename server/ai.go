package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Settings struct {
	MonthDirs   bool   `json:"monthDirs"`
	Parallel    int    `json:"parallel"`
	PerFile     int    `json:"perFile"`
	Connections int    `json:"connections"`
	ChunkMB     int    `json:"chunkMB"`
	Conflict    string `json:"conflict"`
	AI          bool   `json:"ai"`
	Paused      bool   `json:"paused"`
	Provider    string `json:"provider"`
	Endpoint    string `json:"endpoint"`
	Model       string `json:"model"`
	Dimension   int    `json:"dimension"`
	Timeout     int    `json:"timeout"`
	Retries     int    `json:"retries"`
	Consent     bool   `json:"consent"`
	APIKey      string `json:"apiKey,omitempty"`
	HasKey      bool   `json:"hasKey,omitempty"`
}

func defaults() Settings {
	return Settings{MonthDirs: true, Parallel: 3, PerFile: 4, Connections: 8, ChunkMB: 8, Conflict: "rename", Provider: "local", Endpoint: "http://127.0.0.1:8790/embed", Dimension: 512, Timeout: 45, Retries: 2}
}
func (a *App) settings() Settings {
	s := defaults()
	var b string
	if a.db.QueryRow("SELECT value FROM kv WHERE key='settings'").Scan(&b) == nil {
		json.Unmarshal([]byte(b), &s)
	}
	return s
}
func (a *App) saveSettings(s Settings) error {
	v, e := json.Marshal(s)
	if e != nil {
		return e
	}
	_, e = a.db.Exec("INSERT INTO kv VALUES('settings',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", string(v))
	return e
}
func (s Settings) key() string {
	return fid(s.Provider+"|"+s.Endpoint, fmt.Sprintf("%s|%d", s.Model, s.Dimension))
}
func (s Settings) validate() error {
	if s.Parallel < 1 || s.Parallel > 8 || s.PerFile < 1 || s.PerFile > 8 || s.Connections < 1 || s.Connections > 16 || s.ChunkMB < 1 || s.ChunkMB > 32 || !validPolicy(s.Conflict) {
		return fail(400, "传输设置超出范围")
	}
	if s.Provider != "local" && s.Provider != "remote" {
		return fail(400, "模型提供方无效")
	}
	if s.Dimension < 1 || s.Dimension > 65536 || s.Timeout < 1 || s.Timeout > 300 || s.Retries < 0 || s.Retries > 5 {
		return fail(400, "模型参数超出范围")
	}
	if !s.AI {
		return nil
	}
	u, e := url.Parse(s.Endpoint)
	if e != nil || u.User != nil || u.Host == "" {
		return fail(400, "模型服务地址无效")
	}
	ip := net.ParseIP(u.Hostname())
	local := ip != nil && ip.IsLoopback()
	if s.Provider == "local" && !local {
		return fail(400, "本地模型服务须使用回环 IP 地址")
	}
	if !(u.Scheme == "https" || local && u.Scheme == "http") {
		return fail(400, "远程模型服务需要 HTTPS")
	}
	if s.Provider == "remote" && !s.Consent {
		return fail(400, "请确认允许向第三方发送 Data 内图片")
	}
	return nil
}
func (a *App) settingsAPI(w http.ResponseWriter, r *http.Request) error {
	s := a.settings()
	if r.Method == "PUT" {
		old := s
		if e := input(r, &s); e != nil {
			return e
		}
		if s.APIKey == "" && s.Endpoint == old.Endpoint {
			s.APIKey = old.APIKey
		}
		if s.Endpoint != old.Endpoint && s.APIKey == old.APIKey {
			s.APIKey = ""
		}
		s.HasKey = false
		if e := s.validate(); e != nil {
			return e
		}
		if e := a.saveSettings(s); e != nil {
			return e
		}
		a.kickAI()
		a.events.emit("settings")
	}
	s.HasKey = s.APIKey != ""
	s.APIKey = ""
	return reply(w, s)
}
func (a *App) kickAI() {
	select {
	case a.aiSignal <- struct{}{}:
	default:
	}
}
func (a *App) aiLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	a.kickAI()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
		case <-a.aiSignal:
		}
		for a.ctx.Err() == nil {
			s := a.settings()
			if !s.AI || s.Paused {
				break
			}
			var id string
			e := a.db.QueryRow("SELECT f.id FROM files f LEFT JOIN embeddings e ON e.file_id=f.id WHERE f.root IN (SELECT id FROM archive_roots) AND f.kind='images' AND (e.file_id IS NULL OR e.stamp!=f.mtime OR e.provider!=?) ORDER BY f.mtime DESC LIMIT 1", s.key()).Scan(&id)
			if e != nil {
				break
			}
			f, e := a.getFile(id)
			if e != nil {
				continue
			}
			start := time.Now()
			vec, err := a.imageVector(a.ctx, s, f)
			if a.ctx.Err() != nil {
				return
			}
			status := "ready"
			msg := ""
			if err != nil {
				status = "failed"
				msg = err.Error()
			}
			current := a.settings()
			if !current.AI || current.key() != s.key() {
				break
			}
			_, e = a.db.Exec("INSERT INTO embeddings(file_id,stamp,provider,status,vector,error) SELECT id,mtime,?,?,?,? FROM files WHERE id=? AND root IN (SELECT id FROM archive_roots) AND kind='images' AND mtime=? ON CONFLICT(file_id) DO UPDATE SET stamp=excluded.stamp,provider=excluded.provider,status=excluded.status,vector=excluded.vector,error=excluded.error", s.key(), status, pack(vec), msg, id, f.Mtime)
			if e != nil {
				break
			}
			a.aiMu.Lock()
			if err == nil {
				a.aiSpeed = 1 / time.Since(start).Seconds()
			}
			a.aiMu.Unlock()
			a.events.emit("ai")
		}
	}
}
func pack(v []float32) []byte {
	b := make([]byte, len(v)*4)
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(f))
	}
	return b
}
func unpack(b []byte) []float32 {
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return v
}
func (a *App) imageVector(ctx context.Context, s Settings, f File) ([]float32, error) {
	if !isArchive(f.Root) || f.Kind != "images" {
		return nil, fail(403, "仅允许 Data 内的图片")
	}
	fp, e := a.openFile(f)
	if e != nil {
		return nil, e
	}
	defer fp.Close()
	st, e := fp.Stat()
	if e != nil {
		return nil, e
	}
	if st.Size() > 40<<20 {
		return nil, errors.New("模型输入上限为 40 MiB")
	}
	head := make([]byte, 512)
	n, _ := fp.Read(head)
	k, _ := classify(f.Name, head[:n])
	if k != "images" {
		return nil, errors.New("文件内容已改变")
	}
	fp.Seek(0, 0)
	data, e := io.ReadAll(io.LimitReader(fp, (40<<20)+1))
	if e != nil {
		return nil, e
	}
	if len(data) > 40<<20 {
		return nil, errors.New("图片过大")
	}
	return embedding(ctx, s, map[string]string{"image": base64.StdEncoding.EncodeToString(data)})
}
func embedding(ctx context.Context, s Settings, in map[string]string) ([]float32, error) {
	if e := s.validate(); e != nil {
		return nil, e
	}
	in["model"] = s.Model
	body, e := json.Marshal(in)
	if e != nil {
		return nil, e
	}
	cl := http.Client{Timeout: time.Duration(s.Timeout) * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	var last error
	for i := 0; i <= s.Retries; i++ {
		req, e := http.NewRequestWithContext(ctx, "POST", s.Endpoint, bytes.NewReader(body))
		if e != nil {
			return nil, e
		}
		req.Header.Set("Content-Type", "application/json")
		if s.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+s.APIKey)
		}
		res, e := cl.Do(req)
		if e != nil {
			last = e
		} else {
			var out struct {
				Embedding []float32
				Data      []struct{ Embedding []float32 }
			}
			err := json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&out)
			res.Body.Close()
			if res.StatusCode >= 200 && res.StatusCode < 300 {
				if err != nil {
					return nil, errors.New("模型响应格式错误")
				}
				v := out.Embedding
				if len(v) == 0 && len(out.Data) > 0 {
					v = out.Data[0].Embedding
				}
				if len(v) != s.Dimension {
					return nil, fmt.Errorf("模型返回 %d 维，配置为 %d 维", len(v), s.Dimension)
				}
				norm := 0.
				for _, x := range v {
					norm += float64(x) * float64(x)
				}
				if norm == 0 || math.IsInf(norm, 0) || math.IsNaN(norm) {
					return nil, errors.New("模型返回无效向量")
				}
				for j := range v {
					v[j] /= float32(math.Sqrt(norm))
				}
				return v, nil
			}
			last = fmt.Errorf("模型服务 HTTP %d", res.StatusCode)
			if res.StatusCode < 500 && res.StatusCode != 429 {
				break
			}
		}
		if i < s.Retries {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(1<<i) * 250 * time.Millisecond):
			}
		}
	}
	return nil, last
}
func (a *App) aiStatus(w http.ResponseWriter, r *http.Request) error {
	s := a.settings()
	var total, ready, failed int
	var msg string
	a.db.QueryRow("SELECT count(*) FROM files WHERE root IN (SELECT id FROM archive_roots) AND kind='images'").Scan(&total)
	a.db.QueryRow("SELECT count(*) FILTER(WHERE e.status='ready'),count(*) FILTER(WHERE e.status='failed'),coalesce(max(e.error),'') FROM embeddings e JOIN files f ON f.id=e.file_id WHERE f.root IN (SELECT id FROM archive_roots) AND f.kind='images' AND f.mtime=e.stamp AND e.provider=?", s.key()).Scan(&ready, &failed, &msg)
	a.aiMu.Lock()
	speed := a.aiSpeed
	a.aiMu.Unlock()
	return reply(w, map[string]any{"enabled": s.AI, "paused": s.Paused, "ready": ready, "failed": failed, "pending": max(0, total-ready-failed), "speed": speed, "provider": s.Provider, "error": msg})
}
func (a *App) aiControl(w http.ResponseWriter, r *http.Request) error {
	var b struct{ Action string }
	if e := input(r, &b); e != nil {
		return e
	}
	s := a.settings()
	switch b.Action {
	case "pause":
		s.Paused = true
	case "resume":
		s.Paused = false
	case "reindex":
		if _, e := a.db.Exec("DELETE FROM embeddings"); e != nil {
			return e
		}
		s.Paused = false
	default:
		return fail(400, "未知操作")
	}
	if e := a.saveSettings(s); e != nil {
		return e
	}
	a.kickAI()
	a.events.emit("ai")
	return a.aiStatus(w, r)
}
func (a *App) aiSearch(w http.ResponseWriter, r *http.Request) error {
	var b struct{ Query, FileID string }
	if e := input(r, &b); e != nil {
		return e
	}
	s := a.settings()
	if !s.AI {
		return fail(409, "请先启用图片索引")
	}
	var vec []float32
	if b.FileID != "" {
		f, e := a.getFile(b.FileID)
		if e != nil {
			return e
		}
		if !isArchive(f.Root) || f.Kind != "images" {
			return fail(403, "仅允许 Data 内的图片")
		}
		fp, e := a.openFile(f)
		if e != nil {
			return e
		}
		fp.Close()
		var raw []byte
		if e = a.db.QueryRow("SELECT vector FROM embeddings WHERE file_id=? AND provider=? AND stamp=? AND status='ready'", f.ID, s.key(), f.Mtime).Scan(&raw); errors.Is(e, sql.ErrNoRows) {
			return fail(409, "此图片尚未完成索引")
		} else if e != nil {
			return e
		}
		vec = unpack(raw)
	} else {
		if strings.TrimSpace(b.Query) == "" {
			return fail(400, "请输入搜索内容")
		}
		v, e := embedding(r.Context(), s, map[string]string{"text": b.Query})
		if e != nil {
			return fail(502, e.Error())
		}
		vec = v
	}
	rows, e := a.db.Query("SELECT e.file_id,aether_cosine(e.vector,?) AS score FROM embeddings e JOIN files f ON f.id=e.file_id WHERE f.root IN (SELECT id FROM archive_roots) AND f.kind='images' AND f.mtime=e.stamp AND e.status='ready' AND e.provider=? AND f.id!=? ORDER BY score DESC,f.id LIMIT 120", pack(vec), s.key(), b.FileID)
	if e != nil {
		return e
	}
	type hit struct {
		ID    string
		Score float32
	}
	hits := []hit{}
	for rows.Next() {
		var item hit
		if e = rows.Scan(&item.ID, &item.Score); e != nil {
			rows.Close()
			return e
		}
		hits = append(hits, item)
	}
	rows.Close()
	out := []map[string]any{}
	for _, h := range hits {
		f, e := a.getFile(h.ID)
		if e != nil {
			continue
		}
		fp, e := a.openFile(f)
		if e != nil {
			continue
		}
		st, e := fp.Stat()
		fp.Close()
		if e != nil || st.ModTime().UnixMilli() != f.Mtime {
			continue
		}
		out = append(out, map[string]any{"file": f, "score": h.Score})
		if len(out) == 60 {
			break
		}
	}
	return reply(w, out)
}
