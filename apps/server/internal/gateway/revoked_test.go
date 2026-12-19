package gateway

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/redis/go-redis/v9"
)

// 사용자 토큰 버전: 토큰의 tv(없으면 0)가 user_token_version:{email} 보다 작으면 끊긴 세션이다.
func TestRevokedByUserTokenVersion(t *testing.T) {
	mr := miniredis.RunT(t)
	g := &gateway{rdb: redis.NewClient(&redis.Options{Addr: mr.Addr()}), log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx := context.Background()
	old := jwt.MapClaims{"email": "a@example.com"}                     // tv 없음 = 0
	fresh := jwt.MapClaims{"email": "a@example.com", "tv": float64(2)} // JSON 숫자
	if g.revoked(ctx, old) || g.revoked(ctx, fresh) {
		t.Fatal("버전이 없으면 막지 않는다")
	}
	mr.Set("user_token_version:a@example.com", "2")
	if !g.revoked(ctx, old) {
		t.Error("버전 2 뒤 tv 0 토큰은 막혀야 한다")
	}
	if g.revoked(ctx, fresh) {
		t.Error("tv 2 토큰은 통과해야 한다")
	}
	mr.Close() // Redis 가 안 되면 막지 않는다 (가용성 우선)
	if g.revoked(ctx, old) {
		t.Error("Redis 오류에 막았다")
	}
}
