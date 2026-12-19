// Package migrate 는 DB 스키마 마이그레이션이다 (`osi db upgrade`, Python osi.db.migrate·Alembic 을 넘겨받았다).
//
// 판은 Alembic 과 같은 alembic_version 표 한 줄(version_num)에 둔다. 그래서 지금 DB(0007)는 넘겨받을 것이 없고, 옛 이미지로
// 되돌려도 Python 이 같은 표를 읽으며, Go 서비스의 시작 확인(mysql.SchemaReady)도 그대로다. 빈 DB 에는 기준선
// (sql/0007_baseline.sql, Alembic 0007 이 만든 스키마)을 만들고, 그 뒤 판은 sql/NNNN_이름.sql 을 번호 순서로 적용한다.
// 여러 곳에서 동시에 돌아도 MySQL 이름 잠금(Python 과 같은 osi_schema_migrate)으로 한 번에 하나만 돈다.
//
// 넘겨받지 않는 것: alembic_version 없이 표만 있는 옛 DB, 0007 보다 낮은 DB — 마지막 Python 판(release 기록)의 osi db upgrade 로 먼저 올린다.
package migrate

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"

	driver "github.com/go-sql-driver/mysql"
)

//go:embed sql/*.sql
var files embed.FS

const (
	baseline = "0007"
	lockName = "osi_schema_migrate"
	lockWait = 600 // 초
)

// pythonRevisions 는 Alembic 이 남긴 판이다 (기준선보다 낮으면 Go 는 올리지 못한다).
var pythonRevisions = map[string]bool{"0001": true, "0002": true, "0003": true, "0004": true, "0005": true, "0006": true}

type migration struct{ version, name, sql string }

var fileName = regexp.MustCompile(`^(\d{4})_([a-z0-9_]+)\.sql$`)

// load 는 기준선과 그 뒤 판을 번호 순서로 돌려준다.
func load() (base migration, later []migration, err error) {
	entries, err := fs.ReadDir(files, "sql")
	if err != nil {
		return base, nil, err
	}
	for _, e := range entries {
		m := fileName.FindStringSubmatch(e.Name())
		if m == nil {
			return base, nil, fmt.Errorf("마이그레이션 파일 이름이 NNNN_이름.sql 이 아니다: %s", e.Name())
		}
		body, err := files.ReadFile("sql/" + e.Name())
		if err != nil {
			return base, nil, err
		}
		mig := migration{m[1], m[2], string(body)}
		switch {
		case mig.version == baseline && mig.name == "baseline":
			base = mig
		case mig.version > baseline:
			later = append(later, mig)
		default:
			return base, nil, fmt.Errorf("기준선(%s) 이하의 판을 더할 수 없다: %s", baseline, e.Name())
		}
	}
	sort.Slice(later, func(i, j int) bool { return later[i].version < later[j].version })
	for i := 1; i < len(later); i++ {
		if later[i].version == later[i-1].version {
			return base, nil, fmt.Errorf("같은 판이 둘이다: %s", later[i].version)
		}
	}
	if base.sql == "" {
		return base, nil, errors.New("기준선 sql/0007_baseline.sql 이 없다")
	}
	return base, later, nil
}

// Head 는 이 코드가 아는 가장 새 판이다.
func Head() string {
	_, later, err := load()
	if err != nil || len(later) == 0 {
		return baseline
	}
	return later[len(later)-1].version
}

// statements 는 SQL 파일을 문장으로 나눈다 (줄 끝의 ; 로, -- 주석 줄은 뺀다). 문자열 안의 ;줄바꿈 은 쓰지 않는다.
func statements(body string) []string {
	var out []string
	var cur strings.Builder
	for _, line := range strings.Split(body, "\n") {
		if t := strings.TrimSpace(line); t == "" || strings.HasPrefix(t, "--") {
			continue
		}
		cur.WriteString(line)
		cur.WriteString("\n")
		if strings.HasSuffix(strings.TrimSpace(line), ";") {
			out = append(out, strings.TrimSuffix(strings.TrimSpace(cur.String()), ";"))
			cur.Reset()
		}
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}

var dbName = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// EnsureDatabase 는 데이터베이스가 없으면 만든다 (server 는 데이터베이스 없이 붙은 접속).
func EnsureDatabase(ctx context.Context, server *sql.DB, name string) error {
	if !dbName.MatchString(name) {
		return fmt.Errorf("데이터베이스 이름은 영문·숫자·밑줄만 쓸 수 있습니다: %q", name)
	}
	_, err := server.ExecContext(ctx, "CREATE DATABASE IF NOT EXISTS `"+name+"` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci")
	return err
}

// Current 는 DB 의 판이다 (alembic_version 이 없으면 빈 값).
func Current(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (string, error) {
	var v string
	err := q.QueryRowContext(ctx, "SELECT version_num FROM alembic_version LIMIT 1").Scan(&v)
	var me *driver.MySQLError
	if errors.Is(err, sql.ErrNoRows) || errors.As(err, &me) && me.Number == 1146 { // 표 없음
		return "", nil
	}
	return v, err
}

// Upgrade 는 DB 를 이 코드의 head 로 올리고 올린 뒤의 판을 돌려준다. log 는 진행을 한 줄씩 받는다.
func Upgrade(ctx context.Context, db *sql.DB, log func(string)) (string, error) {
	base, later, err := load()
	if err != nil {
		return "", err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	var got sql.NullInt64
	if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(?, ?)", lockName, lockWait).Scan(&got); err != nil {
		return "", err
	}
	if got.Int64 != 1 {
		return "", errors.New("다른 곳에서 마이그레이션 중입니다 (잠금 대기 시간 초과)")
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), "SELECT RELEASE_LOCK(?)", lockName)

	current, err := Current(ctx, conn)
	if err != nil {
		return "", err
	}
	known := map[string]bool{baseline: true}
	for _, m := range later {
		known[m.version] = true
	}
	switch {
	case current == "":
		var tables int
		if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE()").Scan(&tables); err != nil {
			return "", err
		}
		if tables > 0 {
			return "", errors.New("판(alembic_version) 없이 표가 있는 DB 다. 마지막 Python 판의 `osi db upgrade` 로 먼저 넘겨받으세요")
		}
		log("빈 DB 에 기준선을 만듭니다 (" + baseline + ")")
		if err := apply(ctx, conn, base, true); err != nil {
			return "", err
		}
		current = baseline
	case pythonRevisions[current]:
		return "", fmt.Errorf("DB 스키마(%s)가 기준선 %s 보다 낮습니다. 마지막 Python 판의 `osi db upgrade` 로 먼저 올리세요", current, baseline)
	case !known[current]:
		// 이 코드보다 새 판이 이미 적용되었다 (롤백한 이미지로 migrate 를 다시 돈 경우)
		log(fmt.Sprintf("DB 스키마 %s 가 이 버전보다 새롭습니다. 바꾸지 않습니다.", current))
		return current, nil
	}
	for _, m := range later {
		if m.version <= current {
			continue
		}
		log(fmt.Sprintf("마이그레이션 %s_%s", m.version, m.name))
		if err := apply(ctx, conn, m, false); err != nil {
			return "", err
		}
		current = m.version
	}
	return current, nil
}

// apply 는 한 판을 적용하고 판을 적는다. MySQL DDL 은 트랜잭션이 아니어서 중간에 실패하면 손으로 정리해야 한다
// (판은 마지막에만 적어 다시 돌면 같은 판을 처음부터 다시 시도한다).
func apply(ctx context.Context, conn *sql.Conn, m migration, isBaseline bool) error {
	if isBaseline { // 표 순서와 상관없이 외래 키를 만든다
		if _, err := conn.ExecContext(ctx, "SET FOREIGN_KEY_CHECKS = 0"); err != nil {
			return err
		}
		defer conn.ExecContext(context.WithoutCancel(ctx), "SET FOREIGN_KEY_CHECKS = 1")
	}
	for _, stmt := range statements(m.sql) {
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("%s_%s: %w", m.version, m.name, err)
		}
	}
	if isBaseline {
		// Alembic 과 같은 판 표
		if _, err := conn.ExecContext(ctx, "CREATE TABLE alembic_version (version_num VARCHAR(32) NOT NULL,"+
			" CONSTRAINT alembic_version_pkc PRIMARY KEY (version_num))"); err != nil {
			return err
		}
		_, err := conn.ExecContext(ctx, "INSERT INTO alembic_version (version_num) VALUES (?)", m.version)
		return err
	}
	_, err := conn.ExecContext(ctx, "UPDATE alembic_version SET version_num = ?", m.version)
	return err
}
