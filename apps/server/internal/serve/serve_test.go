package serve

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// 테스트 바이너리를 Python 서버 대신 자식으로 띄운다 (OSI_TEST_CHILD 로 동작을 고른다).
func TestMain(m *testing.M) {
	switch os.Getenv("OSI_TEST_CHILD") {
	case "":
		os.Exit(m.Run())
	case "exit":
		code, _ := strconv.Atoi(os.Getenv("OSI_TEST_CODE"))
		os.Exit(code)
	case "drain":
		fakePython("")
	case "probe":
		fakePython(os.Getenv("OSI_TEST_URL"))
	case "listen": // 잠깐 뒤에 서비스 주소를 연다 (Python 서비스가 늦게 뜨는 경우)
		fmt.Println("starting")
		time.Sleep(300 * time.Millisecond)
		ln, err := net.Listen("tcp", os.Getenv("OSI_TEST_LISTEN"))
		if err != nil {
			fmt.Println("listen error", err)
			os.Exit(3)
		}
		defer ln.Close()
		fmt.Println("listening")
		fakePython("")
	}
}

// fakePython 은 Python osi serve 처럼 첫 신호에 드레인(잠깐 뒤 0으로 종료), 두 번째 신호에 바로 7로 끝난다.
func fakePython(probe string) {
	sig := make(chan os.Signal, 2)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	fmt.Println("services=" + os.Getenv("OSI_SERVICES"))
	if probe != "" {
		resp, err := http.Get(probe)
		if err != nil {
			fmt.Println("probe error", err)
		} else {
			body, _ := io.ReadAll(resp.Body)
			fmt.Println("probe", resp.StatusCode, string(body))
		}
	}
	fmt.Println("ready")
	<-sig
	fmt.Println("signal 1")
	select {
	case <-sig:
		fmt.Println("signal 2")
		os.Exit(7)
	case <-time.After(300 * time.Millisecond):
		os.Exit(0)
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type run struct {
	out     *syncBuffer
	logs    *syncBuffer
	signals chan os.Signal
	done    chan int
}

func start(t *testing.T, env []string, ported map[string]Factory, addrs map[string]string) *run {
	t.Helper()
	r := &run{out: &syncBuffer{}, logs: &syncBuffer{}, signals: make(chan os.Signal, 2), done: make(chan int, 1)}
	cfg := Config{
		Environ: append(os.Environ(), env...),
		Signals: r.signals,
		Python:  []string{os.Args[0]},
		Ported:  ported,
		Addrs:   addrs,
		Stdout:  r.out,
		Stderr:  r.out,
		Log:     slog.New(slog.NewJSONHandler(r.logs, nil)),
	}
	go func() { r.done <- Run(cfg) }()
	return r
}

func (r *run) waitFor(t *testing.T, text string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(r.out.String(), text) {
		if time.Now().After(deadline) {
			t.Fatalf("%q 를 기다리다 시간 초과. 출력:\n%s\n로그:\n%s", text, r.out, r.logs)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (r *run) exit(t *testing.T) int {
	t.Helper()
	select {
	case code := <-r.done:
		return code
	case <-time.After(10 * time.Second):
		t.Fatalf("실행기가 끝나지 않는다. 출력:\n%s\n로그:\n%s", r.out, r.logs)
		return 0
	}
}

func TestSplit(t *testing.T) {
	ported := map[string]Factory{"lock": func(func(string) string) (http.Handler, error) { return nil, nil }}
	cases := []struct {
		env        map[string]string
		goSvcs, py string
		err        string
	}{
		{env: nil, py: "gateway,state,lock,execution,secret,workspace,auth,migration"},
		{env: map[string]string{"OSI_GO_SERVICES": "lock"}, goSvcs: "lock", py: "gateway,state,execution,secret,workspace,auth,migration"},
		{env: map[string]string{"OSI_GO_SERVICES": " lock , ", "OSI_SERVICES": "gateway,lock"}, goSvcs: "lock", py: "gateway"},
		// 이 인스턴스가 띄우지 않는 서비스는 Go 목록에 있어도 열지 않는다
		{env: map[string]string{"OSI_GO_SERVICES": "lock", "OSI_SERVICES": "gateway"}, py: "gateway"},
		{env: map[string]string{"OSI_GO_SERVICES": "nope"}, err: "알 수 없는 서비스: nope"},
		// 이 이미지에 Go 판이 없는 서비스는 Python 이 맡는다 (이미지만 되돌려도 뜬다)
		{env: map[string]string{"OSI_GO_SERVICES": "lock,state"}, goSvcs: "lock", py: "gateway,state,execution,secret,workspace,auth,migration"},
		{env: map[string]string{"OSI_SERVICES": "gateway,nope"}, err: "OSI_SERVICES에 알 수 없는 서비스: nope"},
	}
	for _, c := range cases {
		goSvcs, py, _, err := split(func(k string) string { return c.env[k] }, ported)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%v: 오류 %v, 원함 %q", c.env, err, c.err)
			}
			continue
		}
		if err != nil || join(goSvcs) != c.goSvcs || join(py) != c.py {
			t.Errorf("%v: go=%q py=%q err=%v, 원함 go=%q py=%q", c.env, join(goSvcs), join(py), err, c.goSvcs, c.py)
		}
	}
}

func TestFirstSignalDrainsPython(t *testing.T) {
	r := start(t, []string{"OSI_TEST_CHILD=drain"}, nil, nil)
	r.waitFor(t, "ready")
	r.signals <- syscall.SIGTERM
	if code := r.exit(t); code != 0 {
		t.Fatalf("종료 코드 %d, 원함 0. 출력:\n%s", code, r.out)
	}
	out := r.out.String()
	if !strings.Contains(out, "services=gateway,state,lock,execution,secret,workspace,auth,migration") {
		t.Errorf("Python 에 서비스 전부를 맡겨야 한다:\n%s", out)
	}
	if !strings.Contains(out, "signal 1") || strings.Contains(out, "signal 2") {
		t.Errorf("신호를 한 번만 넘겨야 한다:\n%s", out)
	}
}

func TestSecondSignalStopsAtOnce(t *testing.T) {
	r := start(t, []string{"OSI_TEST_CHILD=drain"}, nil, nil)
	r.waitFor(t, "ready")
	r.signals <- syscall.SIGTERM
	r.waitFor(t, "signal 1")
	r.signals <- syscall.SIGINT
	if code := r.exit(t); code != 7 {
		t.Fatalf("종료 코드 %d, 원함 7 (자식 코드). 출력:\n%s", code, r.out)
	}
}

func TestPythonExitWithoutSignalStopsAll(t *testing.T) {
	for _, c := range []struct{ child, want int }{{0, 1}, {3, 3}} {
		r := start(t, []string{"OSI_TEST_CHILD=exit", "OSI_TEST_CODE=" + strconv.Itoa(c.child)}, nil, nil)
		if code := r.exit(t); code != c.want {
			t.Errorf("자식 %d → 종료 코드 %d, 원함 %d", c.child, code, c.want)
		}
	}
}

func TestGoServiceOpensBeforePythonAndClosesAfter(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	ported := map[string]Factory{"lock": func(getenv func(string) string) (http.Handler, error) {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "lock-go") }), nil
	}}
	r := start(t, []string{"OSI_TEST_CHILD=probe", "OSI_TEST_URL=http://" + addr + "/health", "OSI_GO_SERVICES=lock"},
		ported, map[string]string{"lock": addr})
	r.waitFor(t, "ready")
	out := r.out.String()
	if !strings.Contains(out, "probe 200 lock-go") {
		t.Errorf("Python 이 뜰 때 Go lock 이 이미 받아야 한다:\n%s", out)
	}
	if !strings.Contains(out, "services=gateway,state,execution,secret,workspace,auth,migration") {
		t.Errorf("Python 에는 lock 을 빼고 맡겨야 한다:\n%s", out)
	}
	// 드레인 중(자식이 아직 살아 있는 동안)에는 Go 서비스가 계속 받는다
	r.signals <- syscall.SIGTERM
	r.waitFor(t, "signal 1")
	if resp, err := http.Get("http://" + addr + "/health"); err != nil {
		t.Errorf("드레인 중 Go 서비스가 닫혔다: %v", err)
	} else {
		resp.Body.Close()
	}
	if code := r.exit(t); code != 0 {
		t.Fatalf("종료 코드 %d", code)
	}
	if conn, err := net.Dial("tcp", addr); err == nil {
		conn.Close()
		t.Error("자식이 끝난 뒤 Go 서비스가 닫혀야 한다")
	}
}

func TestConfigErrorExitsTwo(t *testing.T) {
	r := start(t, []string{"OSI_TEST_CHILD=drain", "OSI_GO_SERVICES=stat"}, nil, nil)
	if code := r.exit(t); code != 2 {
		t.Fatalf("종료 코드 %d, 원함 2", code)
	}
	if strings.Contains(r.out.String(), "services=") {
		t.Error("설정 오류면 Python 을 띄우지 않아야 한다")
	}
}

// Python server.py 처럼 서비스 사이 주소가 없으면 루프백을 채우고, 있으면(빈 값도) 그대로 둔다.
func TestServiceURLDefaults(t *testing.T) {
	getenv := lookup([]string{"LOCK_WORKSPACE_SERVICE_URL=http://ws:9", "STATE_AUTH_SERVICE_URL="})
	for k, want := range map[string]string{
		"LOCK_AUTH_SERVICE_URL":      "http://127.0.0.1:8006",
		"WORKSPACE_SERVICE_URL":      "http://127.0.0.1:8005",
		"GATEWAY_LOCK_MANAGER_URL":   "http://127.0.0.1:8002",
		"LOCK_WORKSPACE_SERVICE_URL": "http://ws:9",
		"STATE_AUTH_SERVICE_URL":     "",
		"LOCK_DYNAMODB_TABLE":        "",
	} {
		if got := getenv(k); got != want {
			t.Errorf("%s = %q, 원함 %q", k, got, want)
		}
	}
}

func TestNotPortedServiceRunsInPython(t *testing.T) {
	r := start(t, []string{"OSI_TEST_CHILD=drain", "OSI_GO_SERVICES=state"}, nil, nil)
	r.waitFor(t, "ready")
	if !strings.Contains(r.out.String(), "services=gateway,state,lock,") {
		t.Errorf("state 는 Python 이 맡아야 한다:\n%s", r.out)
	}
	if !strings.Contains(r.logs.String(), "아직 Go 판이 없어") {
		t.Errorf("경고를 남겨야 한다:\n%s", r.logs)
	}
	r.signals <- syscall.SIGTERM
	if code := r.exit(t); code != 0 {
		t.Fatalf("종료 코드 %d", code)
	}
}

type drainingHandler struct {
	http.Handler
	drained chan struct{}
}

func (d drainingHandler) Drain() { close(d.drained) }

func TestFirstSignalDrainsGoServices(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	drained := make(chan struct{})
	ported := map[string]Factory{"migration": func(func(string) string) (http.Handler, error) {
		return drainingHandler{http.NotFoundHandler(), drained}, nil
	}}
	r := start(t, []string{"OSI_TEST_CHILD=drain", "OSI_GO_SERVICES=migration"}, ported, map[string]string{"migration": addr})
	r.waitFor(t, "ready")
	r.signals <- syscall.SIGTERM
	select {
	case <-drained:
	case <-time.After(5 * time.Second):
		t.Fatal("첫 신호에 Drain 을 불러야 한다")
	}
	if code := r.exit(t); code != 0 {
		t.Fatalf("종료 코드 %d", code)
	}
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

func TestGoGatewayOpensAfterPythonServices(t *testing.T) {
	gw, ws := freeAddr(t), freeAddr(t)
	ported := map[string]Factory{"gateway": func(getenv func(string) string) (http.Handler, error) {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "gw") }), nil
	}}
	r := start(t, []string{"OSI_TEST_CHILD=listen", "OSI_TEST_LISTEN=" + ws, "OSI_SERVICES=gateway,workspace", "OSI_GO_SERVICES=gateway"},
		ported, map[string]string{"gateway": gw, "workspace": ws})
	r.waitFor(t, "starting")
	if conn, err := net.Dial("tcp", gw); err == nil {
		conn.Close()
		t.Fatal("Python workspace 가 뜨기 전에 gateway 가 열렸다")
	}
	r.waitFor(t, "listening")
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := http.Get("http://" + gw + "/")
		if err == nil {
			resp.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("workspace 가 뜬 뒤에도 gateway 가 열리지 않았다: %v\n%s", err, r.logs)
		}
		time.Sleep(20 * time.Millisecond)
	}
	r.signals <- syscall.SIGTERM
	if code := r.exit(t); code != 0 {
		t.Fatalf("종료 코드 %d", code)
	}
}

func TestSignalBeforePythonIsReadyNeverOpensGateway(t *testing.T) {
	gw, ws := freeAddr(t), freeAddr(t)
	ported := map[string]Factory{"gateway": func(getenv func(string) string) (http.Handler, error) {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}), nil
	}}
	r := start(t, []string{"OSI_TEST_CHILD=listen", "OSI_TEST_LISTEN=" + ws, "OSI_SERVICES=gateway,workspace", "OSI_GO_SERVICES=gateway"},
		ported, map[string]string{"gateway": gw, "workspace": ws})
	r.waitFor(t, "starting")
	r.signals <- syscall.SIGTERM // 자식은 아직 듣지 않는다: 신호를 받으면 끝난다
	r.exit(t)
	if conn, err := net.Dial("tcp", gw); err == nil {
		conn.Close()
		t.Fatal("종료 중에 gateway 가 열렸다")
	}
}

type busyHandler struct {
	http.Handler
	runs *atomic.Int64
}

func (b busyHandler) Drain()        {}
func (b busyHandler) Inflight() int { return int(b.runs.Load()) }

// 첫 신호에는 Go 서비스의 진행 중 Run 이 끝나기를 기다린 뒤에 Python 에 신호를 넘긴다 (Run 이 workspace 를 계속 부른다).
func TestFirstSignalWaitsForGoInflightBeforePython(t *testing.T) {
	runs := &atomic.Int64{}
	runs.Store(1)
	ported := map[string]Factory{"execution": func(func(string) string) (http.Handler, error) {
		return busyHandler{http.NotFoundHandler(), runs}, nil
	}}
	r := start(t, []string{"OSI_TEST_CHILD=drain", "OSI_GO_SERVICES=execution"}, ported, map[string]string{"execution": freeAddr(t)})
	r.waitFor(t, "ready")
	r.signals <- syscall.SIGTERM
	time.Sleep(1500 * time.Millisecond)
	if strings.Contains(r.out.String(), "signal 1") {
		t.Fatal("진행 중 Run 이 있는데 Python 에 신호를 넘겼다")
	}
	runs.Store(0)
	if code := r.exit(t); code != 0 || !strings.Contains(r.out.String(), "signal 1") {
		t.Fatalf("종료 코드 %d:\n%s", code, r.out)
	}
}

// 기다리는 동안 두 번째 신호가 오면 바로 내린다.
func TestSecondSignalSkipsGoInflightWait(t *testing.T) {
	runs := &atomic.Int64{}
	runs.Store(1)
	ported := map[string]Factory{"execution": func(func(string) string) (http.Handler, error) {
		return busyHandler{http.NotFoundHandler(), runs}, nil
	}}
	r := start(t, []string{"OSI_TEST_CHILD=drain", "OSI_GO_SERVICES=execution"}, ported, map[string]string{"execution": freeAddr(t)})
	r.waitFor(t, "ready")
	r.signals <- syscall.SIGTERM
	time.Sleep(300 * time.Millisecond)
	r.signals <- syscall.SIGTERM
	r.exit(t)
	if !strings.Contains(r.out.String(), "signal") {
		t.Fatalf("두 번째 신호에 Python 을 내리지 않았다:\n%s", r.out)
	}
}

// OSI_DRAIN_SECONDS 가 지나면 진행 중 Run 이 남아도 내린다.
func TestGoInflightWaitIsBounded(t *testing.T) {
	runs := &atomic.Int64{}
	runs.Store(1)
	ported := map[string]Factory{"execution": func(func(string) string) (http.Handler, error) {
		return busyHandler{http.NotFoundHandler(), runs}, nil
	}}
	r := start(t, []string{"OSI_TEST_CHILD=drain", "OSI_GO_SERVICES=execution", "OSI_DRAIN_SECONDS=1"}, ported, map[string]string{"execution": freeAddr(t)})
	r.waitFor(t, "ready")
	r.signals <- syscall.SIGTERM
	if code := r.exit(t); code != 0 || !strings.Contains(r.out.String(), "signal 1") {
		t.Fatalf("종료 코드 %d:\n%s", code, r.out)
	}
}

// 모든 서비스가 Go 면 Python 자식을 띄우지 않고, 첫 신호에 바로 내린다 (8e-2 부터 이미지 기본이 이 상태다).
func TestAllGoNoPythonChild(t *testing.T) {
	ported, addrs, names := map[string]Factory{}, map[string]string{}, []string{}
	for _, s := range Services {
		ported[s.Name] = func(func(string) string) (http.Handler, error) { return http.NotFoundHandler(), nil }
		addrs[s.Name] = freeAddr(t)
		names = append(names, s.Name)
	}
	// 자식이 뜨면 "ready" 를 찍는 모드로 둔다 — 찍히면 안 된다
	r := start(t, []string{"OSI_TEST_CHILD=drain", "OSI_GO_SERVICES=" + strings.Join(names, ",")}, ported, addrs)
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(r.logs.String(), "OSI 실행기 준비 완료") {
		if time.Now().After(deadline) {
			t.Fatalf("준비 완료 로그가 없다:\n%s", r.logs)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if strings.Contains(r.out.String(), "ready") || strings.Contains(r.logs.String(), "Python 서버를 띄우지") {
		t.Fatalf("Python 자식을 띄웠다:\n%s", r.out)
	}
	r.signals <- syscall.SIGTERM
	if code := r.exit(t); code != 0 {
		t.Fatalf("종료 코드 %d\n%s", code, r.logs)
	}
}

// Python 명령이 없는데 Go 로 열지 않는 서비스가 있으면 시작하지 않는다 (Python 을 지운 이미지).
func TestNoPythonRefusesUnportedServices(t *testing.T) {
	ported := map[string]Factory{"lock": func(func(string) string) (http.Handler, error) { return http.NotFoundHandler(), nil }}
	r := &run{out: &syncBuffer{}, logs: &syncBuffer{}, signals: make(chan os.Signal, 2), done: make(chan int, 1)}
	cfg := Config{Environ: append(os.Environ(), "OSI_GO_SERVICES=lock"), Signals: r.signals, Ported: ported,
		Addrs: map[string]string{"lock": freeAddr(t)}, Stdout: r.out, Stderr: r.out, Log: slog.New(slog.NewJSONHandler(r.logs, nil))}
	if code := Run(cfg); code != 2 {
		t.Fatalf("종료 코드 %d\n%s", code, r.logs)
	}
	if !strings.Contains(r.logs.String(), "Go 로 열지 않는 서비스") {
		t.Fatalf("로그 %s", r.logs)
	}
}
