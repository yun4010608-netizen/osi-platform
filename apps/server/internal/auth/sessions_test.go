package auth

import (
	"context"
	"net/http"
	"slices"
	"testing"
)

// tv 클레임: 버전이 0 이면 넣지 않고(지금까지와 같은 토큰), 있으면 맨 뒤에 넣는다.
func TestTokenVersionClaim(t *testing.T) {
	s, _, _, _ := refreshService(t)
	u := userInfo{email: "a@example.com", username: "a", provider: "local"}
	if _, ok := s.sign.signedClaims(s.sign.refresh(u, 7))["tv"]; ok {
		t.Error("버전 0 인데 tv 가 있다")
	}
	u.tokenVersion = 3
	if tv := claimInt(s.sign.signedClaims(s.sign.access(u, 30)), "tv"); tv != 3 {
		t.Errorf("tv = %d", tv)
	}
}

// 세션을 끊은 뒤(버전이 오른 뒤) 그 전에 받은 리프레시 토큰은 401. 사용자 조회 전에 거절한다.
func TestRefreshRefusedAfterSessionsRevoked(t *testing.T) {
	s, mr, token, _ := refreshService(t)
	s.revokeSessions(context.Background(), "test", "a@example.com", "a@example.com") // 같은 사용자는 한 번만 올린다
	if v, _ := mr.Get("user_token_version:a@example.com"); v != "1" {
		t.Fatalf("버전 = %q", v)
	}
	if rec := refreshRequest(s.routes(), token); rec.Code != http.StatusUnauthorized {
		t.Fatalf("끊긴 리프레시 토큰: %d %s", rec.Code, rec.Body.String())
	}
}

func TestChangedMembers(t *testing.T) {
	before := []member{{"a", "admin"}, {"b", "member"}, {"d", "member"}}
	after := []member{{"a", "member"}, {"c", "member"}, {"d", "member"}}
	if got := changedMembers(before, after); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("바뀐 멤버 = %v", got)
	}
	if got := changedMembers(before, nil); !slices.Equal(got, []string{"a", "b", "d"}) {
		t.Errorf("팀 삭제 = %v", got)
	}
}
