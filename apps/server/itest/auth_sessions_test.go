//go:build integration

package itest

import (
	"testing"

	"osi/internal/pyjson"
)

// 사용자 세션 끊기 (parity/test_auth_sessions.py 를 옮긴 것, 사용자별 토큰 버전). 한 인스턴스에서 일어난 사건(비밀번호 변경·
// 관리자 임시 비밀번호·비활성화·역할 변경·팀 변경)이 그 전에 발급한 세션을 끊는다. 버전이 0 인 사용자의 토큰에는 tv 가 없다.

// 세션을 끊기 전에는 토큰에 tv 가 없다 (지금까지와 같은 토큰).
func TestAuthTokensHaveNoVersionUntilSessionsAreEnded(t *testing.T) {
	authURL, db := base(t, "auth"), mysqlDB(t)
	tag := "v" + randHex(6)
	authSeed(t, db, tag)
	if tv := authClaim(t, authAccess(t, authLogin(t, authURL, "alice-"+tag, authPassword)), "tv"); tv != nil {
		t.Fatalf("tv %v", tv)
	}
}

// 비밀번호를 바꾸면 다른 세션은 끊기고, 바꾼 세션은 새 버전으로 이어진다.
func TestAuthPasswordChangeEndsOtherSessions(t *testing.T) {
	authURL, db := base(t, "auth"), mysqlDB(t)
	tag := "w" + randHex(6)
	authSeed(t, db, tag)
	user := "alice-" + tag
	access := authAccess(t, authLogin(t, authURL, user, authPassword))
	elsewhere := authRefreshHeaders(t, authLogin(t, authURL, user, authPassword)) // 다른 기기
	r := do(t, authURL, authReq("POST", "/api/v1/auth/change-password", pyjson.KV("old_password", authPassword, "new_password", authNewPassword),
		authBearer(access)))
	if r.Status != 200 {
		t.Fatalf("비밀번호 변경 %d %s", r.Status, r.Body)
	}
	if tv := authClaim(t, authAccess(t, r), "tv"); tv != pyjson.Int("1") {
		t.Fatalf("새 토큰 tv %v", tv)
	}
	if got := authRefresh(t, authURL, elsewhere); got.Status != 401 {
		t.Fatalf("다른 세션 리프레시 %d", got.Status)
	}
	again := authRefresh(t, authURL, authRefreshHeaders(t, r))
	if again.Status != 200 {
		t.Fatalf("바꾼 세션 리프레시 %d %s", again.Status, again.Body)
	}
	if tv := authClaim(t, authAccess(t, again), "tv"); tv != pyjson.Int("1") {
		t.Fatalf("이어진 토큰 tv %v", tv)
	}
}

// 관리자의 변경(역할·비활성화·임시 비밀번호·팀 멤버)은 그 사용자의 세션을 끊는다. 다시 로그인하면 새 버전으로 이어진다.
func TestAuthAdminChangesEndSessions(t *testing.T) {
	authURL, db := base(t, "auth"), mysqlDB(t)
	events := []struct {
		name  string
		rq    func(user string, seeded map[string]string) request
		relog bool
	}{
		{"deactivate", func(user string, _ map[string]string) request {
			return request{Method: "POST", Path: "/api/v1/admin/users/" + user + "/deactivate"}
		}, false},
		{"role", func(user string, _ map[string]string) request {
			return authReq("PUT", "/api/v1/admin/users/"+user+"/role", pyjson.KV("role", "viewer"), nil)
		}, true},
		// alice 는 team2 에 이메일로만 있다: username 으로 더하면 새 멤버
		{"team_member", func(user string, seeded map[string]string) request {
			return authReq("POST", "/api/v1/admin/teams/"+seeded["team2"]+"/members", pyjson.KV("username", user), nil)
		}, true},
		{"temp_password", func(user string, _ map[string]string) request {
			return request{Method: "POST", Path: "/api/v1/admin/users/" + user + "/otp"}
		}, false},
	}
	for _, ev := range events {
		t.Run(ev.name, func(t *testing.T) {
			tag := "a" + randHex(6)
			seeded := authSeed(t, db, tag)
			user := "alice-" + tag
			session := authRefreshHeaders(t, authLogin(t, authURL, user, authPassword))
			if r := do(t, authURL, ev.rq(user, seeded)); r.Status != 200 {
				t.Fatalf("%d %s", r.Status, r.Body)
			}
			if r := authRefresh(t, authURL, session); r.Status != 401 {
				t.Fatalf("끊기지 않았다: %d", r.Status)
			}
			if !ev.relog {
				return
			}
			again := authLogin(t, authURL, user, authPassword)
			if tv := authClaim(t, authAccess(t, again), "tv"); tv != pyjson.Int("1") {
				t.Fatalf("다시 받은 토큰 tv %v", tv)
			}
			if r := authRefresh(t, authURL, authRefreshHeaders(t, again)); r.Status != 200 {
				t.Fatalf("다시 받은 세션 리프레시 %d %s", r.Status, r.Body)
			}
		})
	}
}
