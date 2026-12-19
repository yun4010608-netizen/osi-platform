// Package auth 는 인증 서비스(Python osi.auth, 루프백 :8006)를 옮긴 것이다.
// 토큰 발급자다: 로컬 로그인·TOTP, 액세스/리프레시 JWT(HS256, gateway 와 같은 비밀값), 리프레시 쿠키·CSRF,
// Redis 블랙리스트와 회전 유예 캐시, 내부 API(서비스 토큰, API 토큰 검증), OIDC(JWKS, Run 토큰 RS256).
//
// 관리(설정·사용자·팀·API 토큰 CRUD), Google·SAML·CLI 로그인까지 옮겼다 (5a·5b·5c).
package auth

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"osi/internal/logging"
	"osi/internal/mysql"
)

// handler 는 HTTP 핸들러이면서 끝낼 때 Redis·DB 를 닫는다 (실행기가 Close 를 부른다).
type handler struct {
	http.Handler
	closers []io.Closer
}

func (h handler) Close() error {
	var errs []error
	for _, c := range h.closers {
		errs = append(errs, c.Close())
	}
	return errors.Join(errs...)
}

type service struct {
	cfg  settings
	st   store
	km   keyManager
	rdb  redis.UniversalClient
	sign signer
	log  *slog.Logger
}

// New 는 auth 서비스를 만든다. 설정은 Python auth/config.py 와 같은 AUTH_ 환경 변수이고,
// Python security_check 의 auth 점검도 여기서 한다.
func New(getenv func(string) string) (http.Handler, error) {
	log := logging.New(os.Stdout, "auth", "osi.auth")
	production, err := mysql.Production(getenv)
	if err != nil {
		return nil, err
	}
	cfg, err := loadSettings(getenv)
	if err != nil {
		return nil, err
	}
	if err := securityCheck(getenv, cfg, production, log); err != nil {
		return nil, err
	}
	// 비교 테스트만 Google OAuth 주소를 가짜 서비스로 바꾼다 (parity/auth_fake_google.py 와 같다)
	if base := strings.TrimRight(getenv("OSI_PARITY_GOOGLE_URL"), "/"); base != "" {
		if production {
			return nil, errors.New("OSI_PARITY_GOOGLE_URL 은 비교 테스트용이다: 운영(OSI_ENV=production)에서는 쓰지 않는다")
		}
		google = googleEndpoints{auth: base + "/google/auth", token: base + "/google/token", userinfo: base + "/google/userinfo"}
	}
	db, err := mysql.Open(getenv, mysql.Settings{
		Host: or(getenv("AUTH_MYSQL_HOST"), "localhost"), Port: or(getenv("AUTH_MYSQL_PORT"), "3306"),
		User: or(getenv("AUTH_MYSQL_USER"), "root"), Password: or(getenv("AUTH_MYSQL_PASSWORD"), "password"),
		Database: or(getenv("AUTH_MYSQL_DATABASE"), "osi_platform"),
	})
	if err != nil {
		return nil, err
	}
	// auth 테이블은 0001 이후 바뀌지 않았다
	if err := mysql.SchemaReady(db, getenv, "0001"); err != nil {
		db.Close()
		return nil, err
	}
	opt, err := redis.ParseURL(cfg.redisURL)
	if err != nil {
		db.Close()
		return nil, err
	}
	rdb := redis.NewClient(opt)
	st := store{db: db, now: time.Now}
	svc := service{cfg: cfg, st: st, km: newKeyManager(st, cfg.oidcSecret, cfg.oidcVersion, cfg.oidcMinutes, log), rdb: rdb,
		sign: signer{secret: []byte(cfg.jwtSecret), now: time.Now}, log: log}
	if err := svc.startup(context.Background()); err != nil {
		rdb.Close()
		db.Close()
		return nil, err
	}
	return handler{Handler: svc.routes(), closers: []io.Closer{rdb, db}}, nil
}

// startup 은 Python startup_event 다. 여러 인스턴스가 동시에 떠도 초기 데이터(OIDC 첫 키 등)는 한 번에 하나씩 만든다
// (Python 과 같은 잠금 이름 osi_startup 이라 섞여 떠도 겹치지 않는다). 각 단계의 실패는 경고만 남기고 계속한다.
func (s service) startup(ctx context.Context) error {
	return s.st.lock(ctx, "osi_startup", 300*time.Second, func() error {
		if ok, err := s.st.activeAdminExists(ctx); err == nil && !ok {
			s.log.Warn("활성 관리자 계정이 없습니다. 서버 컨테이너에서 `osi admin create --username <이름> --email <이메일>` 로 첫 관리자를 만드세요.")
		}
		if n, err := s.st.backfillTeamMembers(ctx); err != nil {
			s.log.Warn("Team.members 백필 실패 (서비스 시작은 계속): " + err.Error())
		} else {
			s.log.Info("Team.members 백필 완료", "migrated", n)
		}
		if err := s.rdb.Ping(ctx).Err(); err != nil {
			s.log.Warn("Redis 연결 실패 (서비스 시작은 계속): " + err.Error())
		}
		if err := s.km.ensureInitialKey(ctx); err != nil {
			s.log.Warn("OIDC 키 초기화 실패 (서비스 시작은 계속): " + err.Error())
		}
		return nil
	})
}
