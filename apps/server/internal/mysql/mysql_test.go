package mysql

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

// Python common/database.py · security_check 와 같은 규칙
func TestTLSRules(t *testing.T) {
	cases := []struct {
		env      map[string]string
		insecure bool   // 인증서를 확인하지 않음
		hostname bool   // 호스트 이름까지 확인
		none     bool   // TLS 없음
		err      string // 시작 거부
	}{
		{env: map[string]string{}, hostname: true}, // OSI_ENV 를 빠뜨리면 운영: verify_identity
		{env: map[string]string{"OSI_ENV": "local"}, none: true},
		{env: map[string]string{"OSI_ENV": "local", "OSI_MYSQL_SSL_MODE": "required"}, insecure: true},
		{env: map[string]string{"OSI_ENV": "local", "OSI_MYSQL_SSL_MODE": "verify_ca"}, insecure: true},
		{env: map[string]string{"OSI_MYSQL_SSL_MODE": "required"}, err: "운영에서는 verify_identity"},
		{env: map[string]string{"OSI_ENV": "local", "OSI_MYSQL_SSL_MODE": "tls"}, err: "중 하나여야"},
		{env: map[string]string{"OSI_ENV": "staging"}, err: "OSI_ENV"},
		{env: map[string]string{"OSI_ENV": "local", "OSI_MYSQL_SSL_CA": "/nope/ca.pem"}, err: "파일이 없습니다"},
	}
	for _, c := range cases {
		cfg, err := tlsFor(env(c.env), "db.example.com")
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%v: 오류 %v, 원함 %q", c.env, err, c.err)
			}
			continue
		}
		switch {
		case err != nil:
			t.Errorf("%v: %v", c.env, err)
		case c.none:
			if cfg != nil {
				t.Errorf("%v: TLS 가 없어야 한다", c.env)
			}
		case c.insecure:
			if cfg == nil || !cfg.InsecureSkipVerify {
				t.Errorf("%v: %+v", c.env, cfg)
			}
		case c.hostname:
			if cfg == nil || cfg.InsecureSkipVerify || cfg.ServerName != "db.example.com" {
				t.Errorf("%v: %+v", c.env, cfg)
			}
		}
	}
}

func TestVerifyCAChecksChain(t *testing.T) {
	cfg, err := tlsFor(env(map[string]string{"OSI_ENV": "local", "OSI_MYSQL_SSL_MODE": "verify_ca"}), "h")
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.VerifyPeerCertificate(nil, nil); err == nil {
		t.Error("인증서가 없으면 거부해야 한다")
	}
}
