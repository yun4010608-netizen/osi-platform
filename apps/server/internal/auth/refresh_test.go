package auth

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

// refreshRequest 는 리프레시 토큰 하나로 갱신을 부른다 (CSRF 이중 제출 포함).
func refreshRequest(h http.Handler, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/token/refresh", nil)
	req.AddCookie(&http.Cookie{Name: refreshCookie, Value: token})
	req.AddCookie(&http.Cookie{Name: csrfCookie, Value: "c"})
	req.Header.Set("X-CSRF-Token", "c")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func refreshService(t *testing.T) (service, *miniredis.Miniredis, string, string) {
	t.Helper()
	mr := miniredis.RunT(t)
	s := service{rdb: redis.NewClient(&redis.Options{Addr: mr.Addr()}), sign: signer{secret: []byte(strings.Repeat("s", 40)), now: time.Now},
		log: slog.New(slog.NewTextHandler(testLogOutput(), nil))}
	token := s.sign.refresh(userInfo{email: "a@example.com", username: "a", provider: "local"}, 7)
	return s, mr, token, claim(s.sign.signedClaims(token), "jti")
}

// 회전에서 이긴 요청이 블랙리스트에 표시만 하고 유예 캐시를 아직 쓰지 않은 틈에 온 요청은 캐시를 기다려 같은 결과를 받는다.
// 예전에는 바로 401 이라, 탭 여러 개가 동시에 갱신하면 하나가 로그아웃됐다 (parity test_go_rotates_a_refresh_token_once_under_concurrency 가 가끔 실패).
func TestRefreshDuringRotationWaitsForGrace(t *testing.T) {
	s, mr, token, jti := refreshService(t)
	mr.Set("token_blacklist:"+jti, rotatingMark)
	go func() {
		time.Sleep(200 * time.Millisecond)
		mr.Set("token_grace:"+jti, `{"access_token":"new","token_type":"bearer","expires_in":1800}`)
	}()
	started := time.Now()
	rec := refreshRequest(s.routes(), token)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"new"`) {
		t.Fatalf("회전 중 갱신: %d %s", rec.Code, rec.Body.String())
	}
	if time.Since(started) < 150*time.Millisecond {
		t.Error("캐시를 기다리지 않았다")
	}
}

// 회전이 끝난(또는 로그아웃으로 막힌) 토큰은 기다리지 않는다: 유예 캐시가 있으면 그 결과, 없으면 바로 401.
func TestRefreshOfRevokedTokenDoesNotWait(t *testing.T) {
	s, mr, token, jti := refreshService(t)
	mr.Set("token_blacklist:"+jti, "1")
	started := time.Now()
	if rec := refreshRequest(s.routes(), token); rec.Code != http.StatusUnauthorized {
		t.Fatalf("막힌 토큰: %d %s", rec.Code, rec.Body.String())
	}
	if time.Since(started) > time.Second {
		t.Error("막힌 토큰에서 기다렸다")
	}
	mr.Set("token_grace:"+jti, `{"access_token":"cached"}`)
	if rec := refreshRequest(s.routes(), token); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "cached") {
		t.Fatalf("유예 중: %d %s", rec.Code, rec.Body.String())
	}
}

// 회전 표시는 KEEPTTL 로 "1" 이 된다 (토큰이 끝날 때까지 남는다).
func TestRotationMarkKeepsTTL(t *testing.T) {
	s, mr, _, _ := refreshService(t)
	ctx := context.Background()
	if err := s.rdb.SetNX(ctx, "token_blacklist:j", rotatingMark, time.Hour).Err(); err != nil {
		t.Fatal(err)
	}
	if err := s.rdb.SetArgs(ctx, "token_blacklist:j", "1", redis.SetArgs{KeepTTL: true}).Err(); err != nil {
		t.Fatal(err)
	}
	if v, _ := mr.Get("token_blacklist:j"); v != "1" || mr.TTL("token_blacklist:j") <= 0 {
		t.Fatalf("값 %q TTL %v", v, mr.TTL("token_blacklist:j"))
	}
}
