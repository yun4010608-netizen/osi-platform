package workspace

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"osi/internal/fernet"
	"osi/internal/pyjson"
)

const testFernetKey = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="

// GitHub App JWT: 암호문을 풀어 RS256 으로 서명하고, iss 는 App ID 문자열, exp 는 10분 뒤.
func TestAppJWT(t *testing.T) {
	priv, _ := rsa.GenerateKey(rand.Reader, 2048)
	pemText := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(priv)})
	key, _ := fernet.ParseKey(testFernetKey)
	enc, _ := key.Encrypt(pemText)
	s := &service{encryptionKey: testFernetKey}
	token, err := s.appJWT(&vcsProvider{appID: 12345, pem: enc})
	if err != nil {
		t.Fatal(err)
	}
	claims := jwt.MapClaims{}
	if _, err := jwt.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) { return &priv.PublicKey, nil },
		jwt.WithValidMethods([]string{"RS256"})); err != nil {
		t.Fatal(err)
	}
	if claims["iss"] != "12345" || int64(claims["exp"].(float64))-int64(claims["iat"].(float64)) != 660 {
		t.Errorf("claims %v", claims)
	}
	for _, bad := range []*vcsProvider{{appID: 1, pem: "not-a-token"}, {appID: 1, pem: mustEncrypt(t, key, "not a pem")}} {
		if _, err := s.appJWT(bad); err == nil {
			t.Errorf("깨진 키를 받았다: %q", bad.pem)
		}
	}
	if _, err := (&service{}).appJWT(&vcsProvider{pem: enc}); err == nil {
		t.Error("WS_ENCRYPTION_KEY 없이 풀었다")
	}
}

func mustEncrypt(t *testing.T, k fernet.Key, s string) string {
	t.Helper()
	tok, err := k.Encrypt([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// github 은 2xx 가 아니면 상태를, 시간 초과·연결 실패는 그 종류를 알려 준다. 응답은 키 순서를 지킨다.
func TestGitHubClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app":
			if r.Header.Get("Authorization") != "Bearer ok" || r.Header.Get("Accept") != "application/vnd.github+json" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Write([]byte(`{"name":"osi","permissions":{"contents":"read","checks":"write"}}`))
		case "/slow":
			time.Sleep(200 * time.Millisecond)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()
	s := &service{http: &http.Client{}, githubURL: srv.URL, log: slog.New(slog.DiscardHandler)}
	var info any
	if err := s.github(context.Background(), githubTimeout, http.MethodGet, "/app", "Bearer ok", &info); err != nil {
		t.Fatal(err)
	}
	if got := pyjson.Dumps(info); got != `{"name": "osi", "permissions": {"contents": "read", "checks": "write"}}` {
		t.Errorf("순서가 바뀌었다: %s", got)
	}
	status := func(err error) int {
		var ge *githubError
		if !errors.As(err, &ge) {
			t.Fatalf("githubError 가 아니다: %v", err)
		}
		return ge.status
	}
	if got := status(s.github(context.Background(), githubTimeout, http.MethodGet, "/app", "Bearer bad", &info)); got != 401 {
		t.Errorf("401 이어야 한다: %d", got)
	}
	if got := status(s.github(context.Background(), githubTimeout, http.MethodGet, "/boom", "", &info)); got != 500 {
		t.Errorf("500 이어야 한다: %d", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	var ge *githubError
	if err := s.github(ctx, githubTimeout, http.MethodGet, "/slow", "", &info); !errors.As(err, &ge) || !ge.timeout {
		t.Errorf("시간 초과여야 한다: %v", err)
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	s.githubURL = "http://" + addr
	if err := s.github(context.Background(), githubTimeout, http.MethodGet, "/app", "", &info); !errors.As(err, &ge) || !ge.connect {
		t.Errorf("연결 실패여야 한다: %v", err)
	}
}

// homepage 는 Python urlparse 의 scheme://netloc 과 같다 (기대값은 Python 3.12 로 만들었다).
func TestHomepage(t *testing.T) {
	for in, want := range map[string]string{
		"https://osi.example.com/settings/vcs/callback": "https://osi.example.com", "HTTP://Host:8080/x?y#z": "http://Host:8080",
		"https://user@host/x": "https://user@host", "foo": "://", "/relative/path": "://", "http://[::1]:3000/cb": "http://[::1]:3000",
		"1http://x": "://", "http://a.b?q=1": "http://a.b", "mailto:x@y": "mailto://", "http:/one-slash": "http://", "a+b.c-d://h/p": "a+b.c-d://h",
	} {
		if got, err := homepage(in); err != nil || got != want {
			t.Errorf("homepage(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := homepage("http://[::1/cb"); err == nil {
		t.Error("괄호가 맞지 않는 IPv6 를 받았다")
	}
}
