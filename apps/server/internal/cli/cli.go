// Package cli 는 osi 명령줄의 하위 명령이다 (Python osi/__main__.py 를 넘겨받았다): db, gen-secrets, admin create, healthcheck.
// 옮기지 않은 것: db check·db revision (Python 모델과 Alembic 자동 생성에 매여 있다 — 새 판은 internal/migrate/sql 에 SQL 로 더한다).
package cli

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"

	"osi/internal/execution"
	"osi/internal/migrate"
	"osi/internal/mysql"
)

func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// dbSettings 는 마이그레이션 대상 DB 다. 스키마 주인인 workspace 설정(WS_MYSQL_*)을 따른다 (Python migrate.database_url).
func dbSettings(getenv func(string) string, prefix string) mysql.Settings {
	return mysql.Settings{Host: or(getenv(prefix+"_MYSQL_HOST"), "localhost"), Port: or(getenv(prefix+"_MYSQL_PORT"), "3306"),
		User: or(getenv(prefix+"_MYSQL_USER"), "root"), Password: or(getenv(prefix+"_MYSQL_PASSWORD"), "password"),
		Database: or(getenv(prefix+"_MYSQL_DATABASE"), "osi_platform")}
}

// DB 는 `osi db upgrade|current|redact-plans` 다.
func DB(args []string, getenv func(string) string, out, errOut io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(errOut, "사용법: osi db upgrade|current|redact-plans")
		return 2
	}
	ctx := context.Background()
	settings := dbSettings(getenv, "WS")
	if args[0] == "upgrade" {
		server := settings
		server.Database = ""
		sdb, err := mysql.Open(getenv, server)
		if err == nil {
			err = migrate.EnsureDatabase(ctx, sdb, settings.Database)
			sdb.Close()
		}
		if err != nil {
			fmt.Fprintln(errOut, "DB 를 만들지 못했습니다:", err)
			return 1
		}
	}
	db, err := mysql.Open(getenv, settings)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	defer db.Close()
	switch args[0] {
	case "upgrade":
		v, err := migrate.Upgrade(ctx, db, func(s string) { fmt.Fprintln(out, s) })
		if err != nil {
			fmt.Fprintln(errOut, "마이그레이션 실패:", err)
			return 1
		}
		fmt.Fprintf(out, "DB 스키마: %s\n", v)
	case "current":
		v, err := migrate.Current(ctx, db)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		fmt.Fprintf(out, "DB: %s  head: %s\n", or(v, "(없음)"), migrate.Head())
		if v != migrate.Head() {
			return 1
		}
	case "redact-plans":
		n, err := redactPlans(ctx, db)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		fmt.Fprintf(out, "민감 값을 가린 Run: %d\n", n)
	default:
		fmt.Fprintln(errOut, "사용법: osi db upgrade|current|redact-plans")
		return 2
	}
	return 0
}

// redactPlans 는 저장된 Run 출력의 plan JSON 에서 민감 값을 가린다 (id 순서로 100개씩, 여러 번 돌려도 같다).
func redactPlans(ctx context.Context, db *sql.DB) (int, error) {
	changed, last := 0, ""
	marker := "%" + execution.PlanJSONStart + "%"
	for {
		rows, err := db.QueryContext(ctx, "SELECT id, output, plan_output, apply_output FROM runs WHERE id > ?"+
			" AND (output LIKE ? OR plan_output LIKE ? OR apply_output LIKE ?) ORDER BY id LIMIT 100", last, marker, marker, marker)
		if err != nil {
			return changed, err
		}
		type row struct {
			id  string
			out [3]sql.NullString
		}
		var batch []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.out[0], &r.out[1], &r.out[2]); err != nil {
				rows.Close()
				return changed, err
			}
			batch = append(batch, r)
		}
		rows.Close()
		if len(batch) == 0 {
			return changed, nil
		}
		for _, r := range batch {
			last = r.id
			next, dirty := [3]any{}, false
			for i, v := range r.out {
				if !v.Valid {
					continue
				}
				red := execution.RedactPlanOutput(v.String)
				next[i], dirty = red, dirty || red != v.String
			}
			if !dirty {
				continue
			}
			for i, v := range r.out {
				if !v.Valid {
					next[i] = nil
				}
			}
			if _, err := db.ExecContext(ctx, "UPDATE runs SET output = ?, plan_output = ?, apply_output = ? WHERE id = ?",
				next[0], next[1], next[2], r.id); err != nil {
				return changed, err
			}
			changed++
		}
	}
}

func tokenURLSafe(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// GenSecrets 는 필수 비밀값을 env 형식으로 낸다 (Python generate_secrets_env 와 같은 키·형식).
func GenSecrets(out io.Writer) int {
	key := make([]byte, 32)
	rand.Read(key)
	fernet := base64.URLEncoding.EncodeToString(key) // Fernet.generate_key()
	secret := make([]byte, 32)
	rand.Read(secret)
	jwt := tokenURLSafe(48)
	fmt.Fprintln(out, strings.Join([]string{
		"# osi gen-secrets — 이 값들은 비밀이다. git 에 올리지 말 것.",
		"GATEWAY_JWT_SECRET=" + jwt,
		"AUTH_JWT_SECRET=" + jwt,
		"AUTH_OIDC_KEY_ENCRYPTION_SECRET=" + tokenURLSafe(32),
		"WS_ENCRYPTION_KEY=" + fernet,
		"ENCRYPTION_KEY=" + fernet,
		"SECRET_ENCRYPTION_KEY=" + hex.EncodeToString(secret),
	}, "\n"))
	return 0
}

const minPasswordLength = 12

// AdminCreate 는 `osi admin create --username --email [--name] [--generate]` 다. 비밀번호는 OSI_ADMIN_PASSWORD →
// 터미널 입력(두 번) → (터미널이 없거나 --generate) 무작위. 무작위 비밀번호는 한 번 출력하고 첫 로그인 때 바꾸게 한다.
func AdminCreate(args []string, getenv func(string) string, stdin *os.File, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("osi admin create", flag.ContinueOnError)
	fs.SetOutput(errOut)
	username := fs.String("username", "", "관리자 아이디 (필수)")
	email := fs.String("email", "", "이메일 (필수)")
	name := fs.String("name", "", "이름 (없으면 아이디)")
	generate := fs.Bool("generate", false, "비밀번호를 무작위로 만들어 한 번 출력한다")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *username == "" || *email == "" {
		fmt.Fprintln(errOut, "사용법: osi admin create --username <아이디> --email <이메일> [--name <이름>] [--generate]")
		return 2
	}
	fail := func(msg string) int {
		fmt.Fprintln(errOut, "관리자를 만들지 못했습니다:", msg)
		return 1
	}
	password, generated := getenv("OSI_ADMIN_PASSWORD"), false
	switch {
	case password != "":
	case *generate || !term.IsTerminal(int(stdin.Fd())):
		password, generated = tokenURLSafe(18), true
	default:
		fmt.Fprint(out, "비밀번호: ")
		first, err := term.ReadPassword(int(stdin.Fd()))
		fmt.Fprint(out, "\n비밀번호 확인: ")
		second, err2 := term.ReadPassword(int(stdin.Fd()))
		fmt.Fprintln(out)
		if err != nil || err2 != nil {
			return fail("비밀번호를 읽지 못했습니다.")
		}
		if string(first) != string(second) {
			return fail("비밀번호가 서로 다릅니다.")
		}
		password = string(first)
	}
	if len([]rune(password)) < minPasswordLength {
		return fail(fmt.Sprintf("비밀번호는 %d자 이상이어야 합니다.", minPasswordLength))
	}
	db, err := mysql.Open(getenv, dbSettings(getenv, "AUTH"))
	if err != nil {
		return fail(err.Error())
	}
	defer db.Close()
	// 스키마는 `osi db upgrade` 가 만든다. 마이그레이션 전이면 안내하고 멈춘다
	if err := mysql.SchemaReady(db, getenv, "0001"); err != nil {
		return fail(err.Error())
	}
	pw := []byte(password)
	if len(pw) > 72 { // bcrypt 는 72바이트까지만 본다 (auth 와 같다)
		pw = pw[:72]
	}
	hash, err := bcrypt.GenerateFromPassword(pw, 12)
	if err != nil {
		return fail(err.Error())
	}
	id := make([]byte, 16)
	rand.Read(id)
	id[6], id[8] = id[6]&0x0f|0x40, id[8]&0x3f|0x80
	_, err = db.Exec(`INSERT INTO auth_users (id, username, email, name, password_hash, role, must_change_password, auth_provider,
		is_active, created_at, otp_enabled, otp_verified, otp_failed_attempts) VALUES (?, ?, ?, ?, ?, 'administrator', ?, 'local', 1, ?, 1, 0, 0)`,
		fmt.Sprintf("%x-%x-%x-%x-%x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:16]), *username, *email, or(*name, *username), string(hash),
		generated, time.Now().UTC().Truncate(time.Second))
	if mysql.Duplicate(err) {
		return fail(fmt.Sprintf("이미 있는 사용자입니다: %s / %s", *username, *email))
	}
	if err != nil {
		return fail(err.Error())
	}
	fmt.Fprintf(out, "관리자 %s 를 만들었습니다. 첫 로그인 때 2단계 인증(OTP)을 설정합니다.\n", *username)
	if generated {
		fmt.Fprintf(out, "임시 비밀번호(다시 보여 주지 않음): %s\n첫 로그인 후 바꿔야 합니다.\n", password)
	}
	return 0
}

// Healthcheck 는 컨테이너 헬스체크다: 서버 /health 가 3초 안에 2xx 면 0 (distroless 이미지에는 curl·python 이 없다).
func Healthcheck(args []string, getenv func(string) string, errOut io.Writer) int {
	url := "http://127.0.0.1:" + or(getenv("OSI_PORT"), "8000") + "/health"
	if len(args) == 1 {
		url = args[0]
	}
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		fmt.Fprintf(errOut, "%s: HTTP %d\n", url, resp.StatusCode)
		return 1
	}
	return 0
}
