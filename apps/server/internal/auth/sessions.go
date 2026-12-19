package auth

import (
	"context"
	"errors"
	"strings"

	"github.com/redis/go-redis/v9"
)

// 사용자별 토큰 버전. 올리면 그 전에 발급한 그 사용자의 토큰(액세스·리프레시)이 모두 끊긴다: 토큰에는 발급 때 버전이
// tv 클레임으로 들어가고(0 이면 넣지 않는다), gateway 와 리프레시가 tv 가 지금 버전보다 작으면 거절한다.
// 비밀번호 변경·비활성화·삭제·역할 변경·팀 변경에서 올린다 (2026-12-05 설계).
// 시각 대신 버전을 쓰는 이유: iat 가 초 단위라 같은 초에 새로 받은 토큰(비밀번호 변경 응답)과 구분되지 않는다.
const tokenVersionPrefix = "user_token_version:"

func (s service) tokenVersion(ctx context.Context, email string) (int64, error) {
	if email == "" {
		return 0, nil
	}
	v, err := s.rdb.Get(ctx, tokenVersionPrefix+email).Int64()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	return v, err
}

// revokeSessions 는 사용자들(username 또는 email)의 토큰 버전을 올린다. 실패하면 남기고 요청은 성공시킨다 —
// Redis 가 안 되면 gateway 도 토큰을 막지 않는다 (가용성 우선, 로그아웃 블랙리스트와 같다).
// 같은 요청이 다시 와도 버전이 한 번 더 오를 뿐이다 (그 사이 발급된 토큰도 끊긴다).
func (s service) revokeSessions(ctx context.Context, reason string, identities ...string) {
	seen := map[string]bool{}
	for _, id := range identities {
		email := id
		if id != "" && !strings.Contains(id, "@") {
			u, err := s.st.userByUsername(ctx, id)
			if err != nil {
				s.log.Error("세션 무효화: 사용자 조회 실패: " + id + ": " + err.Error())
				continue
			}
			if u == nil {
				continue // 아직 사용자가 아닌 팀 멤버 이름 등
			}
			email = u.email
		}
		if email == "" || seen[email] {
			continue
		}
		seen[email] = true
		v, err := s.rdb.Incr(context.WithoutCancel(ctx), tokenVersionPrefix+email).Result()
		if err != nil {
			s.log.Error("세션 무효화 실패: " + email + ": " + err.Error())
			continue
		}
		s.audit(true, "sessions_revoked", "email", email, "reason", reason, "token_version", v)
	}
}
