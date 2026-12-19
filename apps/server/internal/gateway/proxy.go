package gateway

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"osi/internal/httpapi"
)

// 프록시는 Python services/proxy.py 를 따르되 세 가지를 고쳤다: 5xx 는 멱등 메서드만 다시 보낸다
// (연결 실패는 요청이 닿지 않았으므로 어느 메서드든 다시 보낸다), 응답 헤더를 합치지 않는다(Set-Cookie 여럿),
// 반복되는 쿼리 키를 모두 보낸다.

// hopByHop 은 주고받지 않는 헤더다. subject 헤더도 늘 지운다: 클라이언트가 위조하지 못하게 (필요한 라우트만 gateway 가 넣는다).
var hopByHop = map[string]bool{
	"Connection": true, "Keep-Alive": true, "Proxy-Authenticate": true, "Proxy-Authorization": true, "Te": true, "Trailers": true,
	"Transfer-Encoding": true, "Upgrade": true, "Host": true, "Content-Length": true, "Content-Encoding": true,
	"X-Subject-User": true, "X-Subject-Roles": true, "X-Subject-Teams": true, "X-Subject-Admin-Teams": true,
}

const (
	proxyAttempts = 2
	proxyBackoff  = 500 * time.Millisecond
	proxyTimeout  = 60 * time.Second
)

type mode int

const (
	plain   mode = iota // proxy_request
	subject             // proxy_request_with_subject: 인증한 주체를 X-Subject-* 로 넣는다
	cookies             // proxy_request_with_cookies (Go 는 늘 Set-Cookie 를 따로 넘기므로 plain 과 같다)
	stream              // proxy_stream: SSE
)

func idempotent(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodPut, http.MethodDelete:
		return true
	}
	return false
}

// subjectHeaders 는 Python build_subject_headers 다.
func subjectHeaders(u *user) map[string]string {
	if u == nil {
		return nil
	}
	return map[string]string{"X-Subject-User": u.identity(), "X-Subject-Roles": joinComma(u.Roles),
		"X-Subject-Teams": joinComma(u.Teams), "X-Subject-Admin-Teams": joinComma(u.AdminTeams)}
}

// target 은 백엔드 주소다. path 에 쿼리가 있으면 httpx 처럼 클라이언트 쿼리와 합친다: 같은 키는 클라이언트 값이 이긴다.
func target(base, path, rawQuery string) string {
	p, q, _ := strings.Cut(path, "?")
	if q == "" {
		if rawQuery == "" {
			return base + p
		}
		return base + p + "?" + rawQuery
	}
	merged, _ := url.ParseQuery(q)
	client, _ := url.ParseQuery(rawQuery)
	for k := range client {
		merged.Del(k)
	}
	var parts []string
	for _, part := range []string{merged.Encode(), rawQuery} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return base + p + "?" + strings.Join(parts, "&")
}

func copyRequestHeaders(dst, src http.Header) {
	for k, vs := range src {
		if !hopByHop[http.CanonicalHeaderKey(k)] {
			dst[k] = append([]string(nil), vs...)
		}
	}
}

// forward 는 백엔드에 한 번(또는 다시) 보낸다. 오류는 Python 과 같은 502·504 문구다.
func (g *gateway) forward(r *http.Request, base, path string, body []byte, extra map[string]string) (*http.Response, error) {
	for attempt := 1; ; attempt++ {
		ctx, cancel := context.WithTimeout(r.Context(), proxyTimeout)
		req, err := http.NewRequestWithContext(ctx, r.Method, target(base, path, r.URL.RawQuery), bytes.NewReader(body))
		if err != nil {
			cancel()
			return nil, err
		}
		copyRequestHeaders(req.Header, r.Header)
		for k, v := range extra {
			req.Header.Set(k, v)
		}
		if len(body) == 0 {
			req.Body, req.ContentLength = http.NoBody, 0
		}
		resp, err := g.client.Do(req)
		if err == nil {
			if resp.StatusCode >= 500 && attempt < proxyAttempts && idempotent(r.Method) {
				resp.Body.Close()
				cancel()
				g.log.Warn("백엔드 응답 5xx, 다시 보낸다", "status", resp.StatusCode, "url", req.URL.String())
				time.Sleep(proxyBackoff * time.Duration(attempt))
				continue
			}
			resp.Body = cancelOnClose{resp.Body, cancel}
			return resp, nil
		}
		cancel()
		var ne net.Error
		var oe *net.OpError
		switch {
		case errors.As(err, &ne) && ne.Timeout():
			g.log.Error("서비스 타임아웃", "url", req.URL.String())
			return nil, gatewayError{http.StatusGatewayTimeout, "백엔드 서비스 응답 시간이 초과되었습니다."}
		case errors.As(err, &oe) && oe.Op == "dial":
			if attempt < proxyAttempts {
				g.log.Warn("서비스 연결 실패, 다시 보낸다", "url", req.URL.String())
				time.Sleep(proxyBackoff * time.Duration(attempt))
				continue
			}
			g.log.Error("서비스 연결 실패 (최종)", "url", req.URL.String())
			return nil, gatewayError{http.StatusBadGateway, "백엔드 서비스에 연결할 수 없습니다."}
		}
		g.log.Error("프록시 요청 실패", "error", err.Error())
		return nil, gatewayError{http.StatusBadGateway, "백엔드 서비스 요청 중 오류가 발생했습니다."}
	}
}

type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c cancelOnClose) Close() error {
	defer c.cancel()
	return c.ReadCloser.Close()
}

type gatewayError struct {
	status int
	detail string
}

func (e gatewayError) Error() string { return e.detail }

// writeError 는 gatewayError 면 그 상태·문구로, 아니면 Python 의 처리되지 않은 예외다: recoverPanics 까지 올려 500.
func (g *gateway) writeError(w http.ResponseWriter, err error) {
	var ge gatewayError
	if errors.As(err, &ge) {
		httpapi.Detail(w, ge.status, ge.detail)
		return
	}
	panic(unhandled{err})
}

type unhandled struct{ err error }

// proxy 는 요청을 백엔드로 보내고 응답을 그대로 돌려준다 (body 가 nil 이면 받은 본문).
func (g *gateway) proxy(w http.ResponseWriter, r *http.Request, b backend, path string, m mode, body []byte) {
	if m == stream {
		g.proxyStream(w, r, b, path)
		return
	}
	if body == nil {
		var err error
		if body, err = readBody(r); err != nil {
			g.writeError(w, err)
			return
		}
	}
	var extra map[string]string
	if m == subject {
		extra = subjectHeaders(userFrom(r))
	}
	resp, err := g.forward(r, g.cfg.backends[b], path, body, extra)
	if err != nil {
		g.writeError(w, err)
		return
	}
	defer resp.Body.Close()
	// 메모리에 다 받은 뒤 보낸다 (Python 과 같다: 상태를 보내기 전에 백엔드 응답이 끝나야 Content-Length 를 안다)
	content, err := io.ReadAll(resp.Body)
	if err != nil {
		g.writeError(w, gatewayError{http.StatusBadGateway, "백엔드 서비스 요청 중 오류가 발생했습니다."})
		return
	}
	for k, vs := range resp.Header {
		if !hopByHop[k] {
			w.Header()[k] = vs
		}
	}
	if enc := resp.Header.Get("Content-Encoding"); enc != "" {
		w.Header().Set("Content-Encoding", enc) // 압축한 본문을 풀지 않고 넘긴다 (Python 은 풀어서 넘겼다)
	}
	if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotModified {
		w.WriteHeader(resp.StatusCode)
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(content))) // Starlette 처럼 늘 (Go 는 큰 응답을 chunked 로 보낸다)
	w.WriteHeader(resp.StatusCode)
	w.Write(content)
}

// proxyStream 은 Run 로그 SSE 다. 백엔드가 200 이 아니면 그 상태와 본문을 돌려준다 (Python 은 늘 200 으로 오류 본문을
// 이벤트처럼 흘렸고, 연결하지 못하면 빈 200 이었다).
func (g *gateway) proxyStream(w http.ResponseWriter, r *http.Request, b backend, path string) {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target(g.cfg.backends[b], path, r.URL.RawQuery), nil)
	if err != nil {
		g.writeError(w, err)
		return
	}
	copyRequestHeaders(req.Header, r.Header)
	client := &http.Client{Transport: g.client.Transport, CheckRedirect: g.client.CheckRedirect} // 읽기 시간 제한 없음
	resp, err := client.Do(req)
	if err != nil {
		g.log.Error("SSE 프록시 연결 실패", "error", err.Error())
		g.writeError(w, gatewayError{http.StatusBadGateway, "백엔드 서비스에 연결할 수 없습니다."})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		for k, vs := range resp.Header {
			if !hopByHop[k] {
				w.Header()[k] = vs
			}
		}
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, resp.Body)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	buf := make([]byte, 32<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) && r.Context().Err() == nil {
				g.log.Warn("SSE 프록시 백엔드 연결 종료", "error", err.Error())
			}
			return
		}
	}
}
