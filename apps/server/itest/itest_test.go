//go:build integration

// Package itest 는 실제 MySQL·Valkey·RabbitMQ·moto 위에서 서비스를 HTTP 로 부르는 통합 시험이다.
// 기대값은 testdata/golden/<서비스>/<이름>.json 이다 (정규화한 응답). 서비스·가짜 서비스는 itest/run.sh 가 띄우고
// 주소를 OSI_ITEST_<서비스> 로 준다. 동작을 일부러 바꿨으면 OSI_ITEST_UPDATE_GOLDEN=1 로 다시 기록하고 diff 를 검토한다.
//
//	go test -tags integration ./itest
package itest

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	driver "github.com/go-sql-driver/mysql"

	"osi/internal/pyjson"
)

// base 는 서비스 주소다 (없으면 건너뛴다).
func base(t *testing.T, service string) string {
	t.Helper()
	v := os.Getenv("OSI_ITEST_" + strings.ToUpper(service))
	if v == "" {
		t.Skipf("OSI_ITEST_%s 가 없다 (itest/run.sh 가 준다)", strings.ToUpper(service))
	}
	return strings.TrimRight(v, "/")
}

// unordered 는 pyjson.Loads 의 값(키 순서를 지키는 Object, 정수 Int)을 일반 JSON 값으로 바꾼다.
func unordered(v any) any {
	switch x := v.(type) {
	case pyjson.Object:
		m := map[string]any{}
		for _, f := range x {
			m[f.Key] = unordered(f.Value)
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = unordered(e)
		}
		return out
	case pyjson.Int:
		n, _ := strconv.ParseFloat(string(x), 64)
		return n
	}
	return v
}

// plain 은 값을 JSON 으로 돌려 비교할 수 있는 모양(map·[]any·float64·string·bool·nil)으로 만든다.
func plain(t *testing.T, v any) any {
	t.Helper()
	raw, err := json.Marshal(unordered(v))
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// golden 은 got 이 Python 판이 낸 기대값과 같은지 본다 (객체 키 순서는 보지 않는다 — parity 의 dict 비교와 같다).
func golden(t *testing.T, name string, got any) {
	t.Helper()
	path := "testdata/golden/" + name + ".json"
	if os.Getenv("OSI_ITEST_UPDATE_GOLDEN") != "" {
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", " ")
		if err := enc.Encode(plain(t, got)); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("기대값 %s 가 없다 (OSI_ITEST_UPDATE_GOLDEN=1 로 기록한다): %v", name, err)
	}
	var want any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if g := plain(t, got); !reflect.DeepEqual(want, g) {
		w, _ := json.MarshalIndent(want, "", " ")
		gg, _ := json.MarshalIndent(g, "", " ")
		t.Errorf("%s 이 기대값과 다르다\n--- 기대값\n%s\n--- 받은 값\n%s", name, w, gg)
	}
}

// request 는 요청 하나다. JSON 이 있으면 본문으로, Content 가 있으면 그대로 보낸다.
type request struct {
	Method, Path string
	JSON         any
	HasJSON      bool
	Params       url.Values
	Content      string
	Headers      map[string]string
}

type response struct {
	Status  int
	Header  http.Header
	Body    []byte
	Decoded any // application/json 이면 JSON, 아니면 문자열
	Ordered any // application/json 이면 키 순서를 지킨 JSON (pyjson.Object), 아니면 문자열
}

var client = &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse // 307 을 따라가지 않는다 (httpx 기본과 같다)
}}

func do(t *testing.T, baseURL string, rq request) response {
	t.Helper()
	u := baseURL + rq.Path
	if len(rq.Params) > 0 {
		u += "?" + rq.Params.Encode()
	}
	var body io.Reader
	ctype := ""
	switch {
	case rq.HasJSON:
		raw, err := json.Marshal(rq.JSON)
		if err != nil {
			t.Fatal(err)
		}
		body, ctype = bytes.NewReader(raw), "application/json"
	case rq.Content != "":
		body = strings.NewReader(rq.Content)
	}
	req, err := http.NewRequest(rq.Method, u, body)
	if err != nil {
		t.Fatal(err)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	for k, v := range rq.Headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := response{Status: resp.StatusCode, Header: resp.Header, Body: raw, Decoded: string(raw), Ordered: string(raw)}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		var v any
		if json.Unmarshal(raw, &v) == nil {
			out.Decoded = v
		}
		if o, err := pyjson.Loads(raw); err == nil {
			out.Ordered = o
		}
	}
	return out
}

// walk 는 JSON 값의 문자열마다 f 를 적용한다.
func walk(v any, f func(string) any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, val := range x {
			out[k] = walk(val, f)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = walk(val, f)
		}
		return out
	case string:
		return f(x)
	}
	return v
}

func deepEqual(a, b any) bool { return reflect.DeepEqual(a, b) }

// mysqlDB 는 서비스와 같은 MySQL(OSI_ITEST_MYSQL=host:port, root/password, osi_platform)이다.
func mysqlDB(t *testing.T) *sql.DB {
	t.Helper()
	addr := base(t, "mysql")
	cfg := driver.NewConfig()
	cfg.User, cfg.Passwd, cfg.Net, cfg.Addr, cfg.DBName, cfg.ParseTime = "root", "password", "tcp", addr, "osi_platform", true
	conn, err := driver.NewConnector(cfg)
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(conn)
	t.Cleanup(func() { db.Close() })
	return db
}
