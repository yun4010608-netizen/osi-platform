//go:build integration

package itest

import (
	"database/sql"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"osi/internal/pyjson"
)

// auth 관리 API (parity/test_auth_admin.py 를 옮긴 것): 인증 설정·사용자·관리자 OTP·팀·API 토큰.

var (
	authAPIToken   = regexp.MustCompile(`osi-[A-Za-z0-9_-]{54}`)
	authSecretKeys = map[string]bool{"temp_password": true, "otp": true}
)

// authSecretsOut 은 parity 의 _secrets_out 이다: 임시 비밀번호와 API 토큰 평문을 자리표시로 (나머지는 authNorm 이).
func authSecretsOut(v any) any {
	switch x := v.(type) {
	case pyjson.Object:
		out := pyjson.Object{}
		for _, f := range x {
			if _, ok := f.Value.(string); ok && authSecretKeys[f.Key] {
				out = append(out, pyjson.Field{Key: f.Key, Value: "<secret>"})
				continue
			}
			out = append(out, pyjson.Field{Key: f.Key, Value: authSecretsOut(f.Value)})
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = authSecretsOut(e)
		}
		return out
	case string:
		return authAPIToken.ReplaceAllString(x, "<api-token>")
	}
	return v
}

func authAdminScenario(t *testing.T, authURL string, db *sql.DB, tag, cert string) []any {
	authSeed(t, db, tag)
	n := authNewNorm(tag)
	var out []any
	authClearSettings(t, db)
	// mine: 다른 판·다른 시험의 행은 빼고, 판마다 무작위인 id 대신 이름으로 정렬
	call := func(rq request, note, sortKey string, mine bool) response {
		r := do(t, authURL, rq)
		body := r.Ordered
		if list, ok := body.([]any); ok && mine {
			kept := []any{}
			for _, x := range list {
				if strings.Contains(pyjson.Dumps(x), tag) {
					kept = append(kept, x)
				}
			}
			body = kept
		}
		if sortKey != "" {
			body = authSorted(body, sortKey)
		}
		path := authUUID.ReplaceAllString(strings.ReplaceAll(rq.Path, tag, "<tag>"), "<uuid>")
		out = append(out, []any{rq.Method, path, note, r.Status, n.norm(authSecretsOut(body))})
		return r
	}
	req := func(method, path string, body any, headers map[string]string, note string) response {
		return call(authReq(method, path, body, headers), note, "", false)
	}
	kv := pyjson.KV
	const admin = "/api/v1/admin"

	// ── 인증 설정 ──
	req("GET", admin+"/auth/settings", nil, nil, "")
	req("PUT", admin+"/auth/google", kv("enabled", "maybe"), nil, "")
	req("PUT", admin+"/auth/google", kv("enabled", true, "client_id", "cid"), nil, "")
	req("PUT", admin+"/auth/google", kv("enabled", true, "client_id", "cid", "client_secret", "google-secret-abcd",
		"allowed_domains", []any{"example.com"}), nil, "")
	req("PUT", admin+"/auth/google", kv("enabled", true, "client_id", "cid2", "client_secret", "****abcd"), nil, "가린 값 유지")
	req("PUT", admin+"/auth/saml", kv("enabled", true, "entity_id", "e"), nil, "")
	req("PUT", admin+"/auth/saml", kv("enabled", true, "entity_id", "e", "sso_url", "http://127.0.0.1:9/sso", "certificate", cert,
		"slo_url", nil), nil, "")
	req("DELETE", admin+"/auth/saml", nil, nil, "")
	req("POST", admin+"/auth/saml/test", nil, nil, "")
	req("PUT", admin+"/auth/local", kv("enabled", false), nil, "")
	req("DELETE", admin+"/auth/google", nil, nil, "로그인 수단이 없어진다")
	req("PUT", admin+"/auth/local", kv("enabled", "yes"), nil, "")
	req("PUT", admin+"/auth/local", pyjson.Object{}, nil, "")
	req("DELETE", admin+"/auth/google", nil, nil, "")
	req("PUT", admin+"/auth/email-whitelist", kv("email_whitelist", "x"), nil, "")
	req("PUT", admin+"/auth/email-whitelist", kv("email_whitelist", []any{"a@example.com", "비@예.한국"}), nil, "")
	req("PUT", admin+"/auth/session-timeout", kv("session_timeout_minutes", 4, "refresh_token_expire_days", 91), nil, "")
	req("PUT", admin+"/auth/session-timeout", kv("session_timeout_minutes", "60", "refresh_token_expire_days", 14), nil, "")
	req("GET", "/api/v1/auth/providers", nil, nil, "")
	var stored string
	if err := db.QueryRow("SELECT settings_json FROM auth_settings WHERE id = 'global'").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	out = append(out, []any{"DB", "auth_settings.global", "", 0, stored})
	authClearSettings(t, db)

	// ── 사용자 ──
	users := func() { call(authReq("GET", admin+"/users", nil, nil), "", "username", true) }
	users()
	req("POST", admin+"/users/invite", kv("email", "new-"+tag+"@example.com", "name", "New", "role", "owner"), nil, "")
	req("POST", admin+"/users/invite", kv("email", "new-"+tag+"@example.com", "name", ""), nil, "")
	req("POST", admin+"/users/invite", kv("name", "x"), nil, "")
	req("POST", admin+"/users/invite", kv("email", "new-"+tag+"@example.com", "name", "New"), nil, "")
	req("POST", admin+"/users/invite", kv("email", "new-"+tag+"@example.com", "name", "Again"), nil, "")
	req("POST", admin+"/users/invite", kv("email", "alice-"+tag+"@other.example", "name", "Alice 2", "role", "operator"), nil, "이름이 겹치면 번호")
	req("PUT", admin+"/users/alice-"+tag+"/role", kv("role", "boss"), nil, "")
	req("PUT", admin+"/users/alice-"+tag+"/role", kv("role", "viewer"), nil, "")
	req("PUT", admin+"/users/ghost-"+tag+"/role", kv("role", "viewer"), nil, "")
	req("POST", admin+"/users/bob-"+tag+"/deactivate", nil, nil, "")
	req("POST", admin+"/users/bob-"+tag+"/activate", nil, nil, "")
	req("POST", admin+"/users/ghost-"+tag+"/activate", nil, nil, "")
	req("GET", admin+"/users/bob-"+tag+"/otp", nil, nil, "")
	req("GET", admin+"/users/ghost-"+tag+"/otp", nil, nil, "")
	req("POST", admin+"/users/eve-"+tag+"/otp", nil, nil, "")
	req("POST", admin+"/users/carol-"+tag+"/otp/enable", nil, nil, "")
	req("GET", admin+"/users/carol-"+tag+"/otp", nil, nil, "")
	req("POST", admin+"/users/bob-"+tag+"/otp/disable", nil, nil, "")
	req("POST", admin+"/users/bob-"+tag+"/otp/enable", nil, nil, "")
	req("GET", admin+"/users/bob-"+tag+"/otp", nil, nil, "")
	req("POST", admin+"/users/nullie-"+tag+"/otp/reset", nil, nil, "")
	req("DELETE", admin+"/users/nullie-"+tag+"/otp", nil, nil, "")
	req("GET", admin+"/users/nullie-"+tag+"/otp", nil, nil, "")
	users()

	// ── 팀 ──
	org := map[string]string{"x-subject-user": "root-" + tag, "x-subject-roles": "administrator"}
	viewer := map[string]string{"x-subject-user": "dave-" + tag, "x-subject-roles": "viewer"}
	lead := map[string]string{"x-subject-user": "bob-" + tag, "x-subject-roles": "operator"}
	teams := func(headers map[string]string, note string) {
		call(authReq("GET", admin+"/teams", nil, headers), note, "name", true)
	}
	req("POST", admin+"/teams", kv("name", ""), nil, "")
	req("POST", admin+"/teams", kv("name", "t-"+tag), viewer, "")
	team := req("POST", admin+"/teams", kv("name", "t-"+tag, "description", "설명", "admins", []any{"bob-" + tag, "", "bob-" + tag}), org, "")
	tid := authStr(team.Decoded, "id")
	if tid == "" {
		t.Fatalf("팀 만들기 %d %s", team.Status, team.Body)
	}
	tp := admin + "/teams/" + tid
	teams(org, "")
	teams(lead, "팀 관리자")
	teams(viewer, "")
	req("GET", tp, nil, lead, "")
	req("GET", tp, nil, viewer, "")
	req("GET", admin+"/teams/"+uuid4(), nil, nil, "")
	req("PUT", tp, kv("name", "t2-"+tag), viewer, "#78")
	req("PUT", tp, kv("description", "바꿈", "name", nil), lead, "")
	req("POST", tp+"/members", kv("username", "carol-"+tag+"@example.com"), lead, "이메일 → username")
	req("POST", tp+"/members", kv("username", "carol-"+tag), lead, "이미 멤버")
	req("POST", tp+"/members", kv("username", "outsider-"+tag, "team_role", "admin"), nil, "")
	req("POST", tp+"/members", kv("username", "x", "team_role", "owner"), nil, "")
	req("POST", tp+"/members", kv("username", "x"), viewer, "")
	req("PUT", tp+"/members/carol-"+tag+"/role", kv("team_role", "admin"), lead, "")
	req("PUT", tp+"/members/nobody/role", kv("team_role", "admin"), nil, "")
	req("DELETE", tp+"/members/outsider-"+tag, nil, nil, "")
	req("DELETE", tp+"/members/outsider-"+tag, nil, nil, "")
	// Python 은 500 뒤 연결을 닫았다: 이 요청만 연결을 닫는다
	req("POST", admin+"/teams", kv("name", "t-"+tag), map[string]string{"Connection": "close"}, "같은 이름")
	req("DELETE", tp, nil, nil, "")
	req("DELETE", tp, nil, nil, "")

	// ── 사용자 삭제 (토큰·팀 멤버십 포함) ──
	req("DELETE", admin+"/users/alice-"+tag, nil, map[string]string{"x-subject-user": "alice-" + tag, "x-subject-roles": "administrator"}, "")
	req("DELETE", admin+"/users/alice-"+tag, nil, org, "")
	req("DELETE", admin+"/users/alice-"+tag, nil, nil, "")

	// ── API 토큰 (nullie 의 것: OTP 를 지웠고 비밀번호는 그대로다) ──
	auth := authBearer(authAccess(t, authLogin(t, authURL, "nullie-"+tag, authPassword)))
	now := time.Now().UTC()
	soon := now.Add(30 * 24 * time.Hour).Format("2006-01-02T15:04:05Z")
	late := now.Add(91 * 24 * time.Hour).Format("2006-01-02T15:04:05Z")
	tokens := func(note string, sortKey string, headers map[string]string) {
		call(authReq("GET", "/api/v1/tokens", nil, headers), note, sortKey, false)
	}
	req("POST", "/api/v1/tokens", kv("description", "d", "scope_type", "x"), nil, "")
	req("POST", "/api/v1/tokens", kv("description", "", "scope_type", "workspace", "expires_at", "nope"), nil, "")
	req("POST", "/api/v1/tokens", kv("description", strings.Repeat("d", 256), "scope_type", "workspace"), nil, "")
	req("POST", "/api/v1/tokens", kv("description", "d", "scope_type", "workspace"), nil, "")
	req("POST", "/api/v1/tokens", kv("description", "d", "scope_type", "project", "scope_resources", []any{"p1"}), nil, "")
	req("POST", "/api/v1/tokens", kv("description", "d", "scope_type", "project", "scope_resources", []any{"p1"}, "expires_at", late), auth, "")
	orgToken := authStr(req("POST", "/api/v1/tokens", kv("description", "org-"+tag, "scope_type", "organization", "expires_at", soon), auth, "").
		Decoded, "id")
	wsToken := authStr(req("POST", "/api/v1/tokens", kv("description", "ws-"+tag, "scope_type", "workspace", "scope_resources", []any{"w1"},
		"expires_at", nil), auth, "").Decoded, "id")
	if orgToken == "" || wsToken == "" {
		t.Fatal("토큰을 만들지 못했다")
	}
	tokens("", "description", auth)
	req("PATCH", "/api/v1/tokens/"+orgToken, pyjson.Object{}, auth, "")
	req("PATCH", "/api/v1/tokens/"+orgToken, kv("scope_type", "organization", "scope_resources", []any{"a"}), auth, "")
	req("PATCH", "/api/v1/tokens/"+orgToken, kv("scope_type", "team"), auth, "")
	req("PATCH", "/api/v1/tokens/"+orgToken, kv("description", "renamed"), auth, "")
	req("PATCH", "/api/v1/tokens/"+orgToken, kv("scope_resources", []any{}), auth, "")
	req("PATCH", "/api/v1/tokens/"+wsToken, kv("scope_resources", []any{}), auth, "")
	req("PATCH", "/api/v1/tokens/"+wsToken, kv("scope_type", "project", "scope_resources", []any{"p9"}), auth, "")
	req("PATCH", "/api/v1/tokens/"+uuid4(), kv("description", "x"), auth, "")
	req("DELETE", "/api/v1/tokens/"+wsToken, nil, auth, "")
	tokens("", "description", auth)
	req("DELETE", "/api/v1/tokens/"+wsToken, nil, auth, "")
	req("DELETE", "/api/v1/tokens/"+wsToken, nil, auth, "")
	authExec(t, db, "UPDATE api_tokens SET expires_at = ? WHERE id = ?", time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), orgToken)
	req("DELETE", "/api/v1/tokens/expired", nil, auth, "")
	tokens("", "", auth)
	tokens("", "", nil)
	return out
}

// 같은 관리 시나리오에 Python 판과 같은 상태 코드·JSON 이고, 설정 행이 Python json.dumps 형식 그대로다.
func TestAuthAdminScenario(t *testing.T) {
	authURL, db, cert := base(t, "auth"), mysqlDB(t), authCert(t)
	t.Cleanup(func() { db.Exec("DELETE FROM auth_settings WHERE id = 'global'") })
	golden(t, "auth/admin_scenario", authCertOut(authAdminScenario(t, authURL, db, "ag"+randHex(6), cert), cert))
}

// 관리자 둘을 동시에 지워도 하나는 남는다 (트랜잭션 안에서 잠그고 센다).
func TestAuthNeverDeletesTheLastAdministratorsConcurrently(t *testing.T) {
	authURL, db := base(t, "auth"), mysqlDB(t)
	authExec(t, db, "UPDATE auth_users SET role = 'viewer' WHERE role = 'administrator'") // 이 시험의 둘만 관리자로
	tag := "la" + randHex(6)
	authSeed(t, db, tag)
	authExec(t, db, "UPDATE auth_users SET role = 'administrator' WHERE username IN (?, ?)", "alice-"+tag, "bob-"+tag)
	codes := authStatuses(authParallel(t, authURL, []request{
		{Method: "DELETE", Path: "/api/v1/admin/users/alice-" + tag}, {Method: "DELETE", Path: "/api/v1/admin/users/bob-" + tag}}))
	if !deepEqual(codes, []int{200, 409}) {
		t.Fatalf("상태 %v", codes)
	}
	if n := authCount(t, db, "SELECT COUNT(*) FROM auth_users WHERE role = 'administrator'"); n != 1 {
		t.Fatalf("관리자 %d 명", n)
	}
}

// 활성 토큰 한도(20개)를 동시에 만들어도 넘지 않는다 (사용자 행을 잠그고 센다).
func TestAuthCapsAPITokensUnderConcurrency(t *testing.T) {
	authURL, db := base(t, "auth"), mysqlDB(t)
	tag := "tl" + randHex(6)
	authSeed(t, db, tag)
	token := authAccess(t, authLogin(t, authURL, "alice-"+tag, authPassword))
	// authSeed 가 넣은 활성 토큰(만료된 것도 is_active 면 센다)만큼 덜 만들 수 있다
	active := authCount(t, db, "SELECT COUNT(*) FROM api_tokens t JOIN auth_users u ON u.id = t.user_id WHERE u.username = ? AND t.is_active = 1",
		"alice-"+tag)
	rqs := make([]request, 25)
	for i := range rqs {
		rqs[i] = authReq("POST", "/api/v1/tokens", pyjson.KV("description", "d", "scope_type", "organization"), authBearer(token))
	}
	created, refused := 0, 0
	for _, c := range authStatuses(authParallel(t, authURL, rqs)) {
		switch c {
		case 201:
			created++
		case 400:
			refused++
		}
	}
	if created != 20-active || refused != 5+active {
		t.Fatalf("만듦 %d, 거절 %d (활성 %d)", created, refused, active)
	}
}

// 팀 멤버를 동시에 더해도 하나도 잃지 않는다 (팀 행을 잠그고 읽고 쓴다).
func TestAuthKeepsConcurrentTeamMemberChanges(t *testing.T) {
	authURL := base(t, "auth")
	tag := "tm" + randHex(6)
	team := do(t, authURL, authReq("POST", "/api/v1/admin/teams", pyjson.KV("name", "t-"+tag), nil))
	id := authStr(team.Decoded, "id")
	if id == "" {
		t.Fatalf("팀 만들기 %d %s", team.Status, team.Body)
	}
	var names []string
	rqs := make([]request, 12)
	for i := range rqs {
		names = append(names, "m"+strconv.Itoa(i)+"-"+tag)
		rqs[i] = authReq("POST", "/api/v1/admin/teams/"+id+"/members", pyjson.KV("username", names[i]), nil)
	}
	for _, r := range authParallel(t, authURL, rqs) {
		if r.Status != 200 {
			t.Fatalf("멤버 더하기 %d %s", r.Status, r.Body)
		}
	}
	got := map[string]bool{}
	for _, m := range authList(do(t, authURL, request{Method: "GET", Path: "/api/v1/admin/teams/" + id}).Decoded, "members") {
		got[authStr(m, "username")] = true
	}
	for _, name := range names {
		if !got[name] {
			t.Errorf("%s 를 잃었다 (%v)", name, got)
		}
	}
	if len(got) != len(names) {
		t.Errorf("멤버 %d 명", len(got))
	}
}
