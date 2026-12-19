package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	driver "github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"

	"osi/internal/execution"
	"osi/internal/fernet"
)

func TestGenSecrets(t *testing.T) {
	var out bytes.Buffer
	GenSecrets(&out)
	v := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n")[1:] {
		k, val, _ := strings.Cut(line, "=")
		v[k] = val
	}
	if v["GATEWAY_JWT_SECRET"] != v["AUTH_JWT_SECRET"] || len(v["AUTH_JWT_SECRET"]) != 64 || len(v["AUTH_OIDC_KEY_ENCRYPTION_SECRET"]) != 43 {
		t.Errorf("JWT·OIDC 비밀값 %v", v)
	}
	if _, err := fernet.ParseKey(v["WS_ENCRYPTION_KEY"]); err != nil || v["ENCRYPTION_KEY"] != v["WS_ENCRYPTION_KEY"] {
		t.Errorf("Fernet 키 %v", err)
	}
	if b, err := hex.DecodeString(v["SECRET_ENCRYPTION_KEY"]); err != nil || len(b) != 32 {
		t.Errorf("SECRET_ENCRYPTION_KEY %v", err)
	}
}

func TestHealthcheck(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer ok.Close()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	defer bad.Close()
	var errOut bytes.Buffer
	if Healthcheck([]string{ok.URL}, os.Getenv, &errOut) != 0 || Healthcheck([]string{bad.URL}, os.Getenv, &errOut) != 1 ||
		Healthcheck([]string{"http://127.0.0.1:1/health"}, os.Getenv, &errOut) != 1 {
		t.Error(errOut.String())
	}
}

// OSI_TEST_MYSQL(host:port, root/password) 이 있으면 빈 DB 에 db upgrade·current, redact-plans, admin create 를 본다.
func TestDBAndAdminCreate(t *testing.T) {
	addr := os.Getenv("OSI_TEST_MYSQL")
	if addr == "" {
		t.Skip("OSI_TEST_MYSQL 이 없다 (CI parity 잡이 준다)")
	}
	host, port, _ := strings.Cut(addr, ":")
	b := make([]byte, 4)
	rand.Read(b)
	name := "osi_cli_" + hex.EncodeToString(b)
	env := map[string]string{"OSI_ENV": "local", "WS_MYSQL_HOST": host, "WS_MYSQL_PORT": port, "WS_MYSQL_DATABASE": name,
		"AUTH_MYSQL_HOST": host, "AUTH_MYSQL_PORT": port, "AUTH_MYSQL_DATABASE": name}
	getenv := func(k string) string { return env[k] }
	var out, errOut bytes.Buffer
	if DB([]string{"current"}, getenv, &out, &errOut) == 0 {
		t.Fatal("없는 DB 가 head 라고 했다")
	}
	if code := DB([]string{"upgrade"}, getenv, &out, &errOut); code != 0 {
		t.Fatalf("upgrade %d: %s", code, errOut.String())
	}
	cfg := driver.NewConfig()
	cfg.User, cfg.Passwd, cfg.Net, cfg.Addr, cfg.DBName, cfg.ParseTime = "root", "password", "tcp", addr, name, true
	conn, _ := driver.NewConnector(cfg)
	db := sql.OpenDB(conn)
	defer db.Close()
	t.Cleanup(func() { db.Exec("DROP DATABASE IF EXISTS `" + name + "`") })
	if code := DB([]string{"current"}, getenv, &out, &errOut); code != 0 {
		t.Fatalf("current %d: %s", code, out.String())
	}

	// redact-plans: 읽을 수 없는 plan JSON 블록은 비운다. 두 번째는 고칠 것이 없다
	// runs 만 본다: 이 연결에서 외래 키 검사를 끄고 워크스페이스 없이 넣는다
	ctx := context.Background()
	c, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.ExecContext(ctx, "SET FOREIGN_KEY_CHECKS = 0"); err != nil {
		t.Fatal(err)
	}
	plan := "plan\n" + execution.PlanJSONStart + "{not json, password=hunter2}___PLAN_JSON_END___\n"
	if _, err := c.ExecContext(ctx, "INSERT INTO runs (id, workspace_id, operation, status, triggered_by, priority, queue_position, created_by,"+
		" is_speculative, plan_ai_summary_status, policy_status, output, plan_output) VALUES ('r1', 'w', 'plan', 'planned', 'api', 0, 0, 'a', 0,"+
		" 'none', 'none', ?, NULL)", plan); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"민감 값을 가린 Run: 1", "민감 값을 가린 Run: 0"} {
		out.Reset()
		if code := DB([]string{"redact-plans"}, getenv, &out, &errOut); code != 0 || !strings.Contains(out.String(), want) {
			t.Fatalf("redact-plans %d: %d %q %s", i, code, out.String(), errOut.String())
		}
	}
	var output string
	var planOutput sql.NullString
	db.QueryRow("SELECT output, plan_output FROM runs WHERE id = 'r1'").Scan(&output, &planOutput)
	if strings.Contains(output, "hunter2") || planOutput.Valid {
		t.Errorf("가리지 않았다: %q %v", output, planOutput)
	}

	// admin create: 환경 변수 비밀번호, 무작위(터미널 아님 → 첫 로그인 때 바꾸기), 짧은 비밀번호·중복은 실패
	pipe, w, _ := os.Pipe()
	w.Close()
	defer pipe.Close()
	env["OSI_ADMIN_PASSWORD"] = "correct horse battery"
	if code := AdminCreate([]string{"--username", "root1", "--email", "r1@example.com"}, getenv, pipe, &out, &errOut); code != 0 {
		t.Fatalf("admin create %d: %s", code, errOut.String())
	}
	var hash, role, uname string
	var mustChange bool
	db.QueryRow("SELECT password_hash, role, name, must_change_password FROM auth_users WHERE username = 'root1'").Scan(&hash, &role, &uname, &mustChange)
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte("correct horse battery")) != nil || role != "administrator" || uname != "root1" || mustChange {
		t.Errorf("관리자 행 %q %q %v", role, uname, mustChange)
	}
	if AdminCreate([]string{"--username", "root1", "--email", "x@example.com"}, getenv, pipe, &out, &errOut) != 1 {
		t.Error("같은 아이디를 받았다")
	}
	env["OSI_ADMIN_PASSWORD"] = "short"
	if AdminCreate([]string{"--username", "root2", "--email", "r2@example.com"}, getenv, pipe, &out, &errOut) != 1 {
		t.Error("짧은 비밀번호를 받았다")
	}
	delete(env, "OSI_ADMIN_PASSWORD")
	out.Reset()
	if code := AdminCreate([]string{"--username", "root3", "--email", "r3@example.com", "--name", "Root"}, getenv, pipe, &out, &errOut); code != 0 ||
		!strings.Contains(out.String(), "임시 비밀번호") {
		t.Fatalf("무작위 비밀번호 %d: %s", code, out.String())
	}
	db.QueryRow("SELECT must_change_password FROM auth_users WHERE username = 'root3'").Scan(&mustChange)
	if !mustChange {
		t.Error("무작위 비밀번호인데 바꾸기 표시가 없다")
	}
}
