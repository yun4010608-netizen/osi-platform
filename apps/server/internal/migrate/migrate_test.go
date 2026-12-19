package migrate

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"

	driver "github.com/go-sql-driver/mysql"
)

func TestStatementsAndLoad(t *testing.T) {
	got := statements("-- 주석\nCREATE TABLE a (\n  x int\n);\n\nCREATE TABLE b (y int);\n-- 끝\n")
	if len(got) != 2 || got[0] != "CREATE TABLE a (\n  x int\n)" || got[1] != "CREATE TABLE b (y int)" {
		t.Fatalf("%q", got)
	}
	base, later, err := load()
	if err != nil || base.version != "0007" || len(statements(base.sql)) != 29 {
		t.Fatalf("기준선 %v %d문장 %v", base.version, len(statements(base.sql)), err)
	}
	if Head() < "0007" || (len(later) == 0 && Head() != "0007") {
		t.Fatalf("head %s", Head())
	}
}

// fingerprint 는 스키마를 비교할 수 있는 줄들로 적는다 (열·색인·외래 키·표 엔진과 collation).
func fingerprint(t *testing.T, db *sql.DB, schema string) string {
	t.Helper()
	queries := []string{
		"SELECT CONCAT_WS(' | ', 'table', TABLE_NAME, ENGINE, TABLE_COLLATION) FROM information_schema.TABLES WHERE TABLE_SCHEMA = ?",
		"SELECT CONCAT_WS(' | ', 'column', TABLE_NAME, LPAD(ORDINAL_POSITION, 3, '0'), COLUMN_NAME, COLUMN_TYPE, IS_NULLABLE," +
			" IFNULL(COLUMN_DEFAULT, '<null>'), IFNULL(COLLATION_NAME, '-'), EXTRA) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = ?",
		"SELECT CONCAT_WS(' | ', 'index', TABLE_NAME, INDEX_NAME, NON_UNIQUE, SEQ_IN_INDEX, COLUMN_NAME)" +
			" FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = ?",
		"SELECT CONCAT_WS(' | ', 'fk', k.TABLE_NAME, k.CONSTRAINT_NAME, k.COLUMN_NAME, k.REFERENCED_TABLE_NAME, k.REFERENCED_COLUMN_NAME," +
			" r.UPDATE_RULE, r.DELETE_RULE) FROM information_schema.KEY_COLUMN_USAGE k JOIN information_schema.REFERENTIAL_CONSTRAINTS r" +
			" ON r.CONSTRAINT_SCHEMA = k.CONSTRAINT_SCHEMA AND r.CONSTRAINT_NAME = k.CONSTRAINT_NAME WHERE k.TABLE_SCHEMA = ?",
	}
	var lines []string
	for _, q := range queries {
		rows, err := db.Query(q, schema)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			lines = append(lines, s)
		}
		rows.Close()
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n") + "\n"
}

// testMySQL 은 OSI_TEST_MYSQL(host:port, root/password, TLS 없음)에 붙는다. 없으면 건너뛴다.
func testMySQL(t *testing.T, database string) *sql.DB {
	t.Helper()
	addr := os.Getenv("OSI_TEST_MYSQL")
	if addr == "" {
		t.Skip("OSI_TEST_MYSQL 이 없다 (CI parity 잡이 준다)")
	}
	cfg := driver.NewConfig()
	cfg.User, cfg.Passwd, cfg.Net, cfg.Addr, cfg.DBName = "root", "password", "tcp", addr, database
	cfg.ParseTime = true
	connector, err := driver.NewConnector(cfg)
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(connector)
	t.Cleanup(func() { db.Close() })
	return db
}

func freshDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	b := make([]byte, 4)
	rand.Read(b)
	name := "osi_migrate_" + hex.EncodeToString(b)
	server := testMySQL(t, "")
	if err := EnsureDatabase(context.Background(), server, name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Exec("DROP DATABASE IF EXISTS `" + name + "`") })
	return testMySQL(t, name), name
}

// 빈 DB 에 만든 기준선이 Alembic 0007 의 스키마(testdata/schema_0007.txt)와 같다. 두 번 돌려도, 동시에 돌려도 한 번만 적용한다.
// OSI_TEST_MIGRATE_GOLDEN=<Alembic 이 만든 데이터베이스> 이면 그 스키마로 testdata 를 다시 쓴다.
func TestUpgradeMatchesAlembic(t *testing.T) {
	if golden := os.Getenv("OSI_TEST_MIGRATE_GOLDEN"); golden != "" {
		db := testMySQL(t, golden)
		if err := os.WriteFile("testdata/schema_0007.txt", []byte(fingerprint(t, db, golden)), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Log("testdata/schema_0007.txt 를 다시 썼다")
	}
	db, name := freshDB(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	results := make([]string, 3)
	errs := make([]error, 3)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = Upgrade(ctx, db, func(string) {})
		}(i)
	}
	wg.Wait()
	for i := range results {
		if errs[i] != nil || results[i] != Head() {
			t.Fatalf("동시 Upgrade %d: %q %v", i, results[i], errs[i])
		}
	}
	if v, err := Upgrade(ctx, db, func(string) {}); err != nil || v != Head() {
		t.Fatalf("다시 Upgrade: %q %v", v, err)
	}
	want, err := os.ReadFile("testdata/schema_0007.txt")
	if err != nil {
		t.Fatal(err)
	}
	got := fingerprint(t, db, name)
	if Head() == "0007" && got != string(want) {
		t.Errorf("기준선이 Alembic 스키마와 다르다:\n%s", diffLines(string(want), got))
	}
}

func diffLines(want, got string) string {
	w, g := map[string]bool{}, map[string]bool{}
	for _, l := range strings.Split(want, "\n") {
		w[l] = true
	}
	for _, l := range strings.Split(got, "\n") {
		g[l] = true
	}
	var out []string
	for l := range w {
		if !g[l] {
			out = append(out, "- "+l)
		}
	}
	for l := range g {
		if !w[l] {
			out = append(out, "+ "+l)
		}
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}

// 넘겨받지 않는 DB 는 고치지 않고 멈춘다. 모르는 더 새 판은 그대로 둔다.
func TestUpgradeRefusesUnknownStates(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		setup   []string
		want    string
		wantErr string
	}{
		{[]string{"CREATE TABLE users (id int)"}, "", "판(alembic_version) 없이"},
		{[]string{"CREATE TABLE alembic_version (version_num VARCHAR(32) NOT NULL PRIMARY KEY)",
			"INSERT INTO alembic_version VALUES ('0003')"}, "", "기준선 0007 보다 낮습니다"},
		{[]string{"CREATE TABLE alembic_version (version_num VARCHAR(32) NOT NULL PRIMARY KEY)",
			"INSERT INTO alembic_version VALUES ('9999')"}, "9999", ""},
	} {
		db, _ := freshDB(t)
		for _, s := range c.setup {
			if _, err := db.Exec(s); err != nil {
				t.Fatal(err)
			}
		}
		got, err := Upgrade(ctx, db, func(string) {})
		if c.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("%v: 오류 %v, want %q", c.setup, err, c.wantErr)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%v: %q %v", c.setup, got, err)
		}
	}
}
