package gateway

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// metrics 는 Python 과 같은 이름의 Prometheus 메트릭이다 (osi_api_requests_total·osi_api_request_duration_seconds,
// authz_fail_open_total·authz_shadow_denials_total). 수집하는 곳이 없어(배포 설정에 수집 설정 없음) 라이브러리 없이
// 텍스트로 낸다. shortcut: 프로세스·런타임 메트릭은 없다. 수집을 붙일 때 prometheus/client_golang 으로 바꾼다.
type metrics struct {
	mu        sync.Mutex
	requests  map[[3]string]float64    // method, endpoint, status
	durations map[[2]string]*histogram // method, endpoint
	failOpen  float64
	shadow    map[string]float64 // reason
}

var buckets = []float64{.005, .01, .025, .05, .075, .1, .25, .5, .75, 1, 2.5, 5, 7.5, 10}

type histogram struct {
	counts []float64
	sum    float64
	count  float64
}

func newMetrics() *metrics {
	return &metrics{requests: map[[3]string]float64{}, durations: map[[2]string]*histogram{}, shadow: map[string]float64{}}
}

func (m *metrics) observe(method, endpoint string, status int, seconds float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests[[3]string{method, endpoint, strconv.Itoa(status)}]++
	h := m.durations[[2]string{method, endpoint}]
	if h == nil {
		h = &histogram{counts: make([]float64, len(buckets))}
		m.durations[[2]string{method, endpoint}] = h
	}
	for i, b := range buckets {
		if seconds <= b {
			h.counts[i]++
		}
	}
	h.sum += seconds
	h.count++
}

func (m *metrics) incFailOpen() {
	m.mu.Lock()
	m.failOpen++
	m.mu.Unlock()
}

func (m *metrics) incShadow(reason string) {
	m.mu.Lock()
	m.shadow[reason]++
	m.mu.Unlock()
}

func label(v string) string { return strconv.Quote(v) }

func num(f float64) string { return strconv.FormatFloat(f, 'g', -1, 64) }

func (m *metrics) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var b strings.Builder
	b.WriteString("# HELP osi_api_requests_total 총 API 요청 수\n# TYPE osi_api_requests_total counter\n")
	keys := make([][3]string, 0, len(m.requests))
	for k := range m.requests {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return strings.Join(keys[i][:], "\x00") < strings.Join(keys[j][:], "\x00") })
	for _, k := range keys {
		fmt.Fprintf(&b, "osi_api_requests_total{method=%s,endpoint=%s,status=%s} %s\n", label(k[0]), label(k[1]), label(k[2]), num(m.requests[k]))
	}
	b.WriteString("# HELP osi_api_request_duration_seconds API 요청 처리 시간(초)\n# TYPE osi_api_request_duration_seconds histogram\n")
	dkeys := make([][2]string, 0, len(m.durations))
	for k := range m.durations {
		dkeys = append(dkeys, k)
	}
	sort.Slice(dkeys, func(i, j int) bool { return dkeys[i][0]+"\x00"+dkeys[i][1] < dkeys[j][0]+"\x00"+dkeys[j][1] })
	for _, k := range dkeys {
		h, l := m.durations[k], fmt.Sprintf("method=%s,endpoint=%s", label(k[0]), label(k[1]))
		for i, bound := range buckets {
			fmt.Fprintf(&b, "osi_api_request_duration_seconds_bucket{%s,le=%q} %s\n", l, num(bound), num(h.counts[i]))
		}
		fmt.Fprintf(&b, "osi_api_request_duration_seconds_bucket{%s,le=\"+Inf\"} %s\n", l, num(h.count))
		fmt.Fprintf(&b, "osi_api_request_duration_seconds_sum{%s} %s\nosi_api_request_duration_seconds_count{%s} %s\n", l, num(h.sum), l, num(h.count))
	}
	fmt.Fprintf(&b, "# HELP authz_fail_open_total authorize 백엔드 도달 불가로 fail-open 처리하여 허용한 요청 수\n# TYPE authz_fail_open_total counter\nauthz_fail_open_total %s\n", num(m.failOpen))
	b.WriteString("# HELP authz_shadow_denials_total shadow 모드에서 실제 차단(403) 없이 기록된 would-be denial 수\n# TYPE authz_shadow_denials_total counter\n")
	reasons := make([]string, 0, len(m.shadow))
	for r := range m.shadow {
		reasons = append(reasons, r)
	}
	sort.Strings(reasons)
	for _, r := range reasons {
		fmt.Fprintf(&b, "authz_shadow_denials_total{reason=%s} %s\n", label(r), num(m.shadow[r]))
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Write([]byte(b.String()))
}
