package main

import (
	"bufio"
	"bytes"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/term"
)

const sessionCookie = "aether_session"
const sessionLifetime = 7 * 24 * time.Hour
const accountSchema = `CREATE TABLE IF NOT EXISTS account(id INTEGER PRIMARY KEY CHECK(id=1),username TEXT NOT NULL,salt BLOB NOT NULL,verifier BLOB NOT NULL,instance TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS sessions(id TEXT PRIMARY KEY,expires INTEGER);
`

func setupAccount(home string) error {
	if err := os.MkdirAll(home, 0700); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", filepath.Join(home, "index.sqlite"))
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA busy_timeout=10000;" + accountSchema); err != nil {
		return err
	}
	_, err = initAccount(db, home)
	return err
}

// Bootstrap credentials are read only when this installation has no account.
func initialCredentials() (string, string, error) {
	user := strings.TrimSpace(os.Getenv("AETHER_INITIAL_USERNAME"))
	password := os.Getenv("AETHER_INITIAL_PASSWORD")
	if password == "" {
		fd := int(os.Stdin.Fd())
		if !term.IsTerminal(fd) {
			return "", "", errors.New("首次启动请在本机终端设置账号，或通过 AETHER_INITIAL_PASSWORD 提供初始密码")
		}
		if user == "" {
			fmt.Fprint(os.Stderr, "首次设置 · 用户名（回车使用 admin）：")
			line, err := bufio.NewReader(os.Stdin).ReadString('\n')
			if err != nil {
				return "", "", err
			}
			user = strings.TrimSpace(line)
		}
		fmt.Fprint(os.Stderr, "设置密码：")
		first, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", "", err
		}
		fmt.Fprint(os.Stderr, "确认密码：")
		second, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", "", err
		}
		if !bytes.Equal(first, second) {
			return "", "", errors.New("两次输入的密码不一致")
		}
		password = string(first)
	}
	if len(password) == 0 || len(password) > 1024 {
		return "", "", errors.New("密码不能为空，最多 1024 字节")
	}
	if user == "" {
		user = "admin"
	}
	return user, password, nil
}

func passwordHash(password string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, password, salt, 600000, 32)
}

func saltedPassword(password string) ([]byte, []byte, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, nil, err
	}
	hash, err := passwordHash(password, salt)
	return salt, hash, err
}

func initAccount(db *sql.DB, home string) (string, error) {
	var instance string
	legacy := filepath.Join(home, "access-token")
	err := db.QueryRow("SELECT instance FROM account WHERE id=1").Scan(&instance)
	if errors.Is(err, sql.ErrNoRows) {
		username, password, e := initialCredentials()
		if e != nil {
			return "", e
		}
		instance = randomID(16)
		// Browser transfer history uses the previous installation's public identifier.
		if old, e := os.ReadFile(legacy); e == nil {
			instance = fid("instance", strings.TrimSpace(string(old)))
		} else if !errors.Is(e, os.ErrNotExist) {
			return "", e
		}
		salt, hash, e := saltedPassword(password)
		if e != nil {
			return "", e
		}
		tx, e := db.Begin()
		if e != nil {
			return "", e
		}
		defer tx.Rollback()
		res, e := tx.Exec("INSERT OR IGNORE INTO account(id,username,salt,verifier,instance) VALUES(1,?,?,?,?)", username, salt, hash, instance)
		if e != nil {
			return "", e
		}
		if n, e := res.RowsAffected(); e != nil {
			return "", e
		} else if n == 1 {
			if _, e = tx.Exec("DELETE FROM sessions"); e != nil {
				return "", e
			}
		}
		if e = tx.Commit(); e != nil {
			return "", e
		}
		err = db.QueryRow("SELECT instance FROM account WHERE id=1").Scan(&instance)
	}
	if err != nil {
		return "", err
	}
	if e := os.Remove(legacy); e != nil && !errors.Is(e, os.ErrNotExist) {
		return "", e
	}
	return instance, nil
}

func sessionHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func requestSession(r *http.Request) string {
	c, e := r.Cookie(sessionCookie)
	if e != nil || len(c.Value) != 64 {
		return ""
	}
	return sessionHash(c.Value)
}

func (a *App) authorized(r *http.Request) bool {
	id := requestSession(r)
	if id == "" {
		return false
	}
	var found int
	return a.db.QueryRow("SELECT 1 FROM sessions WHERE id=? AND expires>?", id, time.Now().Unix()).Scan(&found) == nil
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: value, Path: "/api", MaxAge: age,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil})
}

// Match the verifier again while writing. A concurrent password change invalidates
// a successful password check that started with the previous credentials.
func issueSession(tx *sql.Tx, verifier []byte) (string, error) {
	id := randomID(32)
	now := time.Now()
	if _, e := tx.Exec("DELETE FROM sessions WHERE expires<=?", now.Unix()); e != nil {
		return "", e
	}
	res, e := tx.Exec("INSERT INTO sessions(id,expires) SELECT ?,? FROM account WHERE id=1 AND verifier=?",
		sessionHash(id), now.Add(sessionLifetime).Unix(), verifier)
	if e != nil {
		return "", e
	}
	n, e := res.RowsAffected()
	if e != nil {
		return "", e
	}
	if n == 0 {
		return "", fail(401, "登录状态已变更，请重新登录")
	}
	return id, nil
}

func (a *App) checkPassword(password string) (string, []byte, bool, error) {
	var user string
	var salt, current []byte
	if e := a.db.QueryRow("SELECT username,salt,verifier FROM account WHERE id=1").Scan(&user, &salt, &current); e != nil {
		return "", nil, false, e
	}
	if len(password) == 0 || len(password) > 1024 {
		return user, current, false, nil
	}
	hash, e := passwordHash(password, salt)
	return user, current, subtle.ConstantTimeCompare(hash, current) == 1, e
}

func (a *App) login(w http.ResponseWriter, r *http.Request) error {
	var body struct{ Username, Password string }
	if e := input(r, &body); e != nil {
		return e
	}
	select {
	case a.passwordSlots <- struct{}{}:
		defer func() { <-a.passwordSlots }()
	default:
		return fail(429, "登录请求繁忙，请稍后重试")
	}
	user, current, ok, e := a.checkPassword(body.Password)
	if e != nil {
		return e
	}
	if !ok || strings.TrimSpace(body.Username) != user {
		return fail(401, "用户名或密码不正确")
	}
	tx, e := a.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	id, e := issueSession(tx, current)
	if e != nil {
		return e
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	setSessionCookie(w, r, id, int(sessionLifetime.Seconds()))
	return reply(w, map[string]string{"username": user})
}

func (a *App) changePassword(w http.ResponseWriter, r *http.Request) error {
	var body struct{ CurrentPassword, NewPassword string }
	if e := input(r, &body); e != nil {
		return e
	}
	if len(body.NewPassword) == 0 || len(body.NewPassword) > 1024 {
		return fail(400, "新密码不能为空，最多 1024 字节")
	}
	select {
	case a.passwordSlots <- struct{}{}:
		defer func() { <-a.passwordSlots }()
	default:
		return fail(429, "账号请求繁忙，请稍后重试")
	}
	user, old, ok, e := a.checkPassword(body.CurrentPassword)
	if e != nil {
		return e
	}
	if !ok {
		return fail(400, "当前密码不正确")
	}
	salt, hash, e := saltedPassword(body.NewPassword)
	if e != nil {
		return e
	}
	tx, e := a.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	res, e := tx.Exec("UPDATE account SET salt=?,verifier=? WHERE id=1 AND verifier=? AND EXISTS(SELECT 1 FROM sessions WHERE id=? AND expires>?)",
		salt, hash, old, requestSession(r), time.Now().Unix())
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e != nil {
		return e
	}
	if n != 1 {
		return fail(401, "登录状态已变更，请重新登录")
	}
	if _, e = tx.Exec("DELETE FROM sessions"); e != nil {
		return e
	}
	id, e := issueSession(tx, hash)
	if e != nil {
		return e
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	setSessionCookie(w, r, id, int(sessionLifetime.Seconds()))
	a.events.emit("auth")
	return reply(w, map[string]string{"username": user})
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) error {
	if _, err := a.db.Exec("DELETE FROM sessions WHERE id=?", requestSession(r)); err != nil {
		return err
	}
	setSessionCookie(w, r, "", -1)
	a.events.emit("auth")
	return reply(w, true)
}
