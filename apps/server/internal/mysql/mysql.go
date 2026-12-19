// Package mysql 은 Python common/database.py · environment.py 와 같은 규칙으로 MySQL 에 붙는다.
//
//   - OSI_ENV: local | production (기본 production, 빠뜨려도 엄격한 쪽)
//   - OSI_MYSQL_SSL_MODE: disabled | required | verify_ca | verify_identity (운영 기본 verify_identity, 로컬 기본 disabled)
//   - OSI_MYSQL_SSL_CA: CA 묶음 파일 (없으면 시스템 CA). 경로를 줬는데 파일이 없으면 시작하지 않는다
//   - 운영에서 verify_ca·verify_identity 가 아니면 시작하지 않는다 (Python security_check 와 같다)
//
// 시각은 UTC, 갱신 행 수는 SQLAlchemy MySQL 처럼 "맞은 행" 이다 (clientFoundRows).
package mysql

import (
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	driver "github.com/go-sql-driver/mysql"
)

// Production 은 OSI_ENV 를 읽는다. 기본은 production 이다.
func Production(getenv func(string) string) (bool, error) {
	switch v := strings.ToLower(strings.TrimSpace(getenv("OSI_ENV"))); v {
	case "", "production":
		return true, nil
	case "local":
		return false, nil
	default:
		return false, fmt.Errorf("OSI_ENV 는 local 또는 production 이어야 합니다: %q", v)
	}
}

type Settings struct {
	Host, Port, User, Password, Database string
}

// Open 은 접속 풀을 만든다. 접속은 처음 쓸 때 맺는다.
func Open(getenv func(string) string, s Settings) (*sql.DB, error) {
	cfg := driver.NewConfig()
	cfg.User, cfg.Passwd, cfg.DBName = s.User, s.Password, s.Database
	cfg.Net, cfg.Addr = "tcp", net.JoinHostPort(s.Host, s.Port)
	cfg.ParseTime, cfg.Loc = true, time.UTC
	cfg.ClientFoundRows = true
	cfg.Collation = "utf8mb4_unicode_ci" // osi db upgrade 가 만든 DB 의 기본 collation
	tlsConfig, err := tlsFor(getenv, s.Host)
	if err != nil {
		return nil, err
	}
	cfg.TLS = tlsConfig
	connector, err := driver.NewConnector(cfg)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(connector)
	// SQLAlchemy 기본 풀(5 + 넘침 10)과 비슷하게. 오래된 접속은 서버(wait_timeout)보다 먼저 버린다.
	db.SetMaxOpenConns(15)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)
	return db, nil
}

func tlsFor(getenv func(string) string, host string) (*tls.Config, error) {
	production, err := Production(getenv)
	if err != nil {
		return nil, err
	}
	mode := strings.ToLower(strings.TrimSpace(getenv("OSI_MYSQL_SSL_MODE")))
	if mode == "" {
		mode = "disabled"
		if production {
			mode = "verify_identity"
		}
	}
	switch mode {
	case "disabled", "required", "verify_ca", "verify_identity":
	default:
		return nil, fmt.Errorf("OSI_MYSQL_SSL_MODE 는 disabled, required, verify_ca, verify_identity 중 하나여야 합니다: %q", mode)
	}
	if production && mode != "verify_ca" && mode != "verify_identity" {
		return nil, fmt.Errorf("OSI_MYSQL_SSL_MODE: 운영에서는 verify_identity(또는 verify_ca)여야 합니다 (현재 %s)", mode)
	}
	roots, err := rootCAs(strings.TrimSpace(getenv("OSI_MYSQL_SSL_CA")))
	if err != nil {
		return nil, err
	}
	switch mode {
	case "disabled":
		return nil, nil
	case "required":
		// 암호화만 하고 서버 인증서는 확인하지 않는다
		return &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}, nil
	case "verify_ca":
		// 인증서 체인은 확인하고 호스트 이름은 보지 않는다
		return &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12,
			VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
				return verifyChain(raw, roots)
			}}, nil
	default:
		return &tls.Config{ServerName: host, RootCAs: roots, MinVersion: tls.VersionTLS12}, nil
	}
}

// rootCAs 는 OSI_MYSQL_SSL_CA 파일, 없으면 nil(시스템 CA)이다.
func rootCAs(path string) (*x509.CertPool, error) {
	if path == "" {
		return nil, nil
	}
	pem, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("OSI_MYSQL_SSL_CA: 파일이 없습니다: %s", path)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("OSI_MYSQL_SSL_CA: PEM 인증서가 없습니다: %s", path)
	}
	return pool, nil
}

func verifyChain(raw [][]byte, roots *x509.CertPool) error {
	if len(raw) == 0 {
		return errors.New("서버 인증서가 없다")
	}
	certs := make([]*x509.Certificate, len(raw))
	for i, b := range raw {
		c, err := x509.ParseCertificate(b)
		if err != nil {
			return err
		}
		certs[i] = c
	}
	inter := x509.NewCertPool()
	for _, c := range certs[1:] {
		inter.AddCert(c)
	}
	_, err := certs[0].Verify(x509.VerifyOptions{Roots: roots, Intermediates: inter})
	return err
}

// SchemaReady 는 마이그레이션(osi db upgrade)이 돌았는지 본다. Go 는 스키마를 바꾸지 않는다.
// 리비전 비교는 하지 않는다: Go 서비스의 테이블이 마지막으로 바뀐 리비전 이후면 된다 (호출하는 쪽이 정한다).
func SchemaReady(db *sql.DB, getenv func(string) string, minRevision string) error {
	if v := strings.ToLower(getenv("OSI_DB_UPGRADE_ON_START")); v == "1" || v == "true" || v == "yes" {
		return nil // 한 대만 띄우는 로컬 편의: Python 이 시작하며 올린다
	}
	var revision string
	if err := db.QueryRow("SELECT version_num FROM alembic_version LIMIT 1").Scan(&revision); err != nil {
		return fmt.Errorf("DB 스키마가 마이그레이션되지 않았습니다. 서버를 띄우기 전에 `osi db upgrade` 를 실행하세요: %w", err)
	}
	if revision < minRevision {
		return fmt.Errorf("DB 스키마(%s)가 이 버전에 필요한 %s 보다 뒤처졌습니다. `osi db upgrade` 를 먼저 실행하세요", revision, minRevision)
	}
	return nil
}

// Duplicate 는 유일 키 충돌(1062)이다.
func Duplicate(err error) bool {
	var me *driver.MySQLError
	return errors.As(err, &me) && me.Number == 1062
}
