package main

import (
	"bytes"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestAccountUpgradeAndRotation(t *testing.T) {
	configureTestAccount(t)
	home := t.TempDir()
	old := "previous-installation-key"
	if e := os.WriteFile(filepath.Join(home, "access-token"), []byte(old), 0600); e != nil {
		t.Fatal(e)
	}
	db, e := sql.Open("sqlite", filepath.Join(home, "index.sqlite"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec("CREATE TABLE sessions(id TEXT PRIMARY KEY,expires INTEGER); INSERT INTO sessions VALUES('legacy-cookie', 4102444800)"); e != nil {
		t.Fatal(e)
	}
	db.Close()
	a, e := newApp(home, "", "")
	if e != nil {
		t.Fatal(e)
	}
	if a.instance != fid("instance", old) {
		t.Fatal("migration changed installation identity")
	}
	if _, e = os.Stat(filepath.Join(home, "access-token")); !os.IsNotExist(e) {
		t.Fatal("legacy login file still exists")
	}
	var sessions int
	if e = a.db.QueryRow("SELECT COUNT(*) FROM sessions").Scan(&sessions); e != nil || sessions != 0 {
		t.Fatal("legacy sessions survived migration", e)
	}
	s := httptest.NewServer(a.handler())
	defer func() { s.Close(); a.close() }()
	request := func(method, path, payload string, cookie *http.Cookie, bearer string, expected int) *http.Cookie {
		t.Helper()
		req, e := http.NewRequest(method, s.URL+"/api/v1/"+path, bytes.NewBufferString(payload))
		if e != nil {
			t.Fatal(e)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		res, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		if res.StatusCode != expected {
			b, _ := io.ReadAll(res.Body)
			t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, b)
		}
		for _, v := range res.Cookies() {
			if v.Name == sessionCookie {
				return v
			}
		}
		return nil
	}
	login := func(pass string, code int) *http.Cookie {
		return request("POST", "auth", fmt.Sprintf(`{"username":%q,"password":%q}`, testUsername, pass), nil, "", code)
	}
	request("POST", "auth", `{"token":"previous-installation-key"}`, nil, "", 401)
	request("GET", "overview", "", nil, old, 401)
	request("POST", "auth", fmt.Sprintf(`{"username":"other","password":%q}`, testPassword), nil, "", 401)
	one, two := login(testPassword, 200), login(testPassword, 200)
	if one == nil || two == nil || !one.HttpOnly {
		t.Fatal("missing session cookie")
	}
	request("PUT", "account/password", `{"currentPassword":"bad","newPassword":"new pass"}`, one, "", 400)
	next := request("PUT", "account/password", fmt.Sprintf(`{"currentPassword":%q,"newPassword":"new pass"}`, testPassword), one, "", 200)
	request("GET", "overview", "", one, "", 401)
	request("GET", "overview", "", two, "", 401)
	request("GET", "overview", "", next, "", 200)
	login(testPassword, 401)
	s.Close()
	a.close()
	t.Setenv("AETHER_INITIAL_USERNAME", "other")
	t.Setenv("AETHER_INITIAL_PASSWORD", "unused-bootstrap-password")
	a, e = newApp(home, "", "")
	if e != nil {
		t.Fatal(e)
	}
	s = httptest.NewServer(a.handler())
	login(testPassword, 401)
	request("GET", "overview", "", next, "", 200)
	request("DELETE", "auth", "", next, "", 200)
	request("GET", "overview", "", next, "", 401)
	login("unused-bootstrap-password", 401)
	login("new pass", 200)
}

func TestSpeedTestRanges(t *testing.T) {
	f := startFixture(t, t.TempDir())
	defer f.close()
	if code, _ := f.call("GET", "speedtest", nil, nil, false); code != 401 {
		t.Fatal(code)
	}
	code, whole := f.call("GET", "speedtest", nil, map[string]string{"Range": "bytes=0-6291455"}, true)
	if code != 206 || len(whole) != 6<<20 {
		t.Fatal("bad single stream", code, len(whole))
	}
	length := len(whole) / 4
	for i := 0; i < 4; i++ {
		start := i * length
		code, part := f.call("GET", "speedtest", nil, map[string]string{"Range": fmt.Sprintf("bytes=%d-%d", start, start+length-1)}, true)
		if code != 206 || !bytes.Equal(part, whole[start:start+length]) {
			t.Fatal("bad speedtest range", i)
		}
	}
}
