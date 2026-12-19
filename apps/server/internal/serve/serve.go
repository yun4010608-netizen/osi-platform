// Package serve 는 서버 컨테이너의 PID 1 로 도는 실행기다.
//
// Go 로 옮긴 서비스(OSI_GO_SERVICES)는 여기서 Python 과 같은 주소로 열고, 남은 서비스는
// Python `osi serve` 를 자식 프로세스로 띄워 맡긴다 (OSI_SERVICES = 남은 서비스).
// 종료는 Python server.py 와 같다: 첫 신호에 드레인(자식에게 넘김), 두 번째 신호에 바로 내림,
// 하나가 예기치 않게 죽으면 전체를 내림 (compose restart · k8s 가 다시 띄운다).
package serve

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Service 는 Python server.py SERVICES 와 같은 이름·포트·순서다.
type Service struct {
	Name string
	Port int
}

var Services = []Service{
	{"gateway", 8000}, {"state", 8001}, {"lock", 8002}, {"execution", 8003},
	{"secret", 8004}, {"workspace", 8005}, {"auth", 8006}, {"migration", 8007},
}

// Factory 는 Go 로 옮긴 서비스의 HTTP 핸들러를 만든다.
type Factory func(getenv func(string) string) (http.Handler, error)

type Config struct {
	Environ []string // 자식에게도 그대로 넘긴다
	Signals <-chan os.Signal
	Python  []string // 남은 서비스를 맡길 명령 (비면 모두 Go 여야 한다)
	Ported  map[string]Factory
	Addrs   map[string]string // 테스트에서 주소를 바꾼다
	Stdout  io.Writer
	Stderr  io.Writer
	Log     *slog.Logger
}

func Run(cfg Config) int {
	log := cfg.Log
	getenv := lookup(cfg.Environ)
	goSvcs, pySvcs, notPorted, err := split(getenv, cfg.Ported)
	if err != nil {
		log.Error(err.Error())
		return 2
	}
	if len(notPorted) > 0 {
		log.Warn("OSI_GO_SERVICES 에 있지만 이 이미지에는 아직 Go 판이 없어 Python 이 맡는다", "services", strings.Join(notPorted, ","))
	}
	if len(pySvcs) > 0 && len(cfg.Python) == 0 { // 이미지에 Python 이 없다
		log.Error("Go 로 열지 않는 서비스가 있다 (OSI_GO_SERVICES 를 확인한다)", "services", join(pySvcs))
		return 2
	}
	grace, err := seconds(getenv("OSI_GRACEFUL_SHUTDOWN_SECONDS"), 30)
	if err != nil {
		log.Error("OSI_GRACEFUL_SHUTDOWN_SECONDS 가 정수가 아니다", "error", err.Error())
		return 2
	}

	// Go 서비스를 먼저 연다: Python gateway 가 문을 열 때 이미 요청을 받을 수 있어야 한다.
	var servers []*http.Server
	var closers []io.Closer                       // 서비스가 끝낼 때 정리할 것 (감사 로그 비우기, DB 닫기)
	var drainers []interface{ Drain() }           // 첫 종료 신호에 새 일을 그만 받는 것 (큐 소비자)
	var inflighters []interface{ Inflight() int } // 드레인 동안 끝나기를 기다릴 일 (execution 의 Run)
	drain := func() {
		for _, d := range drainers {
			d.Drain()
		}
	}
	inflight := func() int {
		n := 0
		for _, i := range inflighters {
			n += i.Inflight()
		}
		return n
	}
	var closeOnce sync.Once
	failed := make(chan error, len(goSvcs))
	// shutdown 은 Go 서비스를 내리고(grace 0 이면 바로) 서비스의 Close 를 한 번 부른다.
	shutdown := func(grace time.Duration) {
		stop(servers, grace)
		closeOnce.Do(func() {
			for _, c := range closers {
				if err := c.Close(); err != nil {
					log.Error("Go 서비스 정리 실패", "error", err.Error())
				}
			}
		})
	}
	open := func(s Service, h http.Handler) error {
		ln, err := net.Listen("tcp", address(cfg, getenv, s))
		if err != nil {
			return err
		}
		srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
		servers = append(servers, srv)
		go func() {
			if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
				failed <- fmt.Errorf("%s: %w", s.Name, err)
			}
		}()
		return nil
	}
	// gateway(외부 포트)는 Python 이 맡은 백엔드가 모두 포트를 연 뒤에 연다 (Python server.py 의 마지막 단계와 같다).
	// 먼저 열면 lb 가 healthy 로 보고 보낸 요청이 아직 뜨지 않은 workspace·execution 으로 가 502 가 난다.
	var gateway *Service
	var gatewayHandler http.Handler
	for _, s := range goSvcs {
		h, err := cfg.Ported[s.Name](getenv)
		if err != nil {
			log.Error("Go 서비스를 만들지 못했다", "service_name", s.Name, "error", err.Error())
			shutdown(0)
			return 1
		}
		if c, ok := h.(io.Closer); ok {
			closers = append(closers, c)
		}
		if d, ok := h.(interface{ Drain() }); ok {
			drainers = append(drainers, d)
		}
		if i, ok := h.(interface{ Inflight() int }); ok {
			inflighters = append(inflighters, i)
		}
		if s.Name == "gateway" && len(pySvcs) > 0 {
			gateway, gatewayHandler = &s, h
			continue
		}
		if err := open(s, h); err != nil {
			log.Error("Go 서비스 포트를 열지 못했다", "service_name", s.Name, "error", err.Error())
			shutdown(0)
			return 1
		}
	}

	var child *exec.Cmd
	exited := make(chan int, 1)
	if len(pySvcs) > 0 {
		child = exec.Command(cfg.Python[0], cfg.Python[1:]...)
		// 같은 키가 둘이면 os/exec 는 뒤의 값을 쓴다
		child.Env = append(slices.Clone(cfg.Environ), "OSI_SERVICES="+join(pySvcs))
		child.Stdout, child.Stderr = cfg.Stdout, cfg.Stderr
		// 터미널 Ctrl-C 같은 프로세스 그룹 신호가 자식에게 따로 가지 않게 한다 (실행기가 한 번만 넘긴다).
		// shortcut: 실행기가 SIGKILL 로 죽으면 호스트에서는 자식이 남는다. 컨테이너는 PID 1 이 죽으면 함께 끝난다.
		child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		if err := child.Start(); err != nil {
			log.Error("Python 서버를 띄우지 못했다", "error", err.Error())
			shutdown(0)
			return 1
		}
		go func() {
			_ = child.Wait()
			exited <- exitCode(child.ProcessState)
		}()
	}
	var ready chan struct{} // gateway 를 미뤘으면 Python 서비스가 모두 포트를 열 때 닫힌다
	stopWaiting := make(chan struct{})
	defer close(stopWaiting)
	if gateway != nil {
		ready = make(chan struct{})
		go waitListening(pySvcs, func(s Service) string { return address(cfg, getenv, s) }, ready, stopWaiting)
		log.Info("Python 서비스가 준비되면 gateway 를 연다", "go_services", join(goSvcs), "python_services", join(pySvcs))
	} else {
		log.Info("OSI 실행기 준비 완료", "go_services", join(goSvcs), "python_services", join(pySvcs))
	}

	drainFor, err := seconds(getenv("OSI_DRAIN_SECONDS"), 300)
	if err != nil {
		log.Error("OSI_DRAIN_SECONDS 가 정수가 아니다", "error", err.Error())
		shutdown(0)
		return 2
	}
	// waitDrained 는 Go 서비스의 진행 중 일(Run)이 0 이 되거나 drainFor 가 지나면 닫힌다.
	// 그동안 Python 자식(workspace)과 Go 서비스(lock·state)는 그대로 둔다: Run 이 잠금·State·Run 상태를 계속 부른다.
	waitDrained := func() chan struct{} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			deadline := time.Now().Add(drainFor)
			for inflight() > 0 && time.Now().Before(deadline) {
				select {
				case <-stopWaiting:
					return
				case <-time.After(time.Second):
				}
			}
		}()
		return done
	}
	var drained chan struct{} // 첫 신호 뒤 진행 중 Run 을 기다리는 동안
	var pending os.Signal

	signals := 0
	for {
		select {
		case <-ready:
			ready = nil
			if signals > 0 { // 종료 중이면 열지 않는다
				continue
			}
			if err := open(*gateway, gatewayHandler); err != nil {
				failed <- fmt.Errorf("gateway: %w", err)
				continue
			}
			log.Info("OSI 실행기 준비 완료", "go_services", join(goSvcs), "python_services", join(pySvcs))
		case <-drained:
			drained = nil
			log.Info("진행 중 Run 드레인이 끝났다", "inflight", inflight())
			if child == nil {
				shutdown(grace)
				return 0
			}
			_ = child.Process.Signal(pending)
			log.Info("종료 신호를 Python 서버에 넘겼다. 드레인이 끝나면 Go 서비스를 내린다", "signal", pending.String())
		case sig := <-cfg.Signals:
			signals++
			if signals == 1 {
				drain()
				if n := inflight(); n > 0 {
					log.Info("진행 중 Run 이 끝나기를 기다린다 (두 번째 신호면 바로 내린다)", "inflight", n, "drain_seconds", drainFor.Seconds())
					pending, drained = sig, waitDrained()
					continue
				}
			}
			drained = nil
			if child != nil {
				_ = child.Process.Signal(sig)
			}
			if child == nil {
				shutdown(grace)
				return 0
			}
			if signals == 1 {
				log.Info("종료 신호를 Python 서버에 넘겼다. 드레인이 끝나면 Go 서비스를 내린다", "signal", sig.String())
			} else {
				log.Warn("두 번째 종료 신호: 바로 내린다", "signal", sig.String())
				shutdown(0)
			}
		case code := <-exited:
			// Go 서비스는 자식이 끝난 뒤에 내린다: 드레인 중인 Run 이 잠금·State 를 계속 부른다.
			shutdown(grace)
			if signals == 0 {
				log.Error("Python 서버가 예기치 않게 종료되어 전체를 내린다", "exit_code", code)
				if code == 0 {
					return 1
				}
			}
			return code
		case err := <-failed:
			log.Error("Go 서비스가 예기치 않게 종료되어 전체를 내린다", "error", err.Error())
			shutdown(grace)
			if child != nil {
				// Python 도 서비스 하나가 죽으면 드레인 없이 내린다: 두 번째 신호가 드레인을 건너뛴다.
				// 신호 둘이 한 번에 오면 하나로 합쳐질 수 있어 사이를 둔다.
				_ = child.Process.Signal(syscall.SIGTERM)
				time.Sleep(time.Second)
				_ = child.Process.Signal(syscall.SIGTERM)
				<-exited
			}
			return 1
		}
	}
}

// waitListening 은 서비스가 모두 TCP 연결을 받을 때 ready 를 닫는다 (Python 의 server.started 와 같은 기준).
func waitListening(svcs []Service, addr func(Service) string, ready, stop chan struct{}) {
	for _, s := range svcs {
		for {
			if conn, err := net.DialTimeout("tcp", addr(s), time.Second); err == nil {
				conn.Close()
				break
			}
			select {
			case <-stop:
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	close(ready)
}

// split 은 이 인스턴스가 띄울 서비스를 Go 가 열 것과 Python 에 맡길 것으로 나눈다 (Services 순서).
// 모르는 이름(오타)은 오류다. 이 이미지에 아직 Go 판이 없는 서비스는 Python 이 맡는다:
// env 는 그대로 둔 채 이미지만 이전 판으로 되돌려도 서버가 뜬다.
func split(getenv func(string) string, ported map[string]Factory) (goSvcs, pySvcs []Service, notPorted []string, err error) {
	known := map[string]bool{}
	for _, s := range Services {
		known[s.Name] = true
	}
	selected := map[string]bool{}
	for _, n := range names(getenv("OSI_SERVICES")) {
		if !known[n] {
			return nil, nil, nil, fmt.Errorf("OSI_SERVICES에 알 수 없는 서비스: %s", n)
		}
		selected[n] = true
	}
	inGo := map[string]bool{}
	for _, n := range names(getenv("OSI_GO_SERVICES")) {
		if !known[n] {
			return nil, nil, nil, fmt.Errorf("OSI_GO_SERVICES에 알 수 없는 서비스: %s", n)
		}
		if ported[n] == nil {
			notPorted = append(notPorted, n)
			continue
		}
		inGo[n] = true
	}
	for _, s := range Services {
		if len(selected) > 0 && !selected[s.Name] {
			continue
		}
		if inGo[s.Name] {
			goSvcs = append(goSvcs, s)
		} else {
			pySvcs = append(pySvcs, s)
		}
	}
	return goSvcs, pySvcs, notPorted, nil
}

// address 는 Python _build_server 와 같다: gateway 만 OSI_HOST:OSI_PORT, 나머지는 루프백.
func address(cfg Config, getenv func(string) string, s Service) string {
	if a, ok := cfg.Addrs[s.Name]; ok {
		return a
	}
	if s.Name == "gateway" {
		return net.JoinHostPort(or(getenv("OSI_HOST"), "0.0.0.0"), or(getenv("OSI_PORT"), "8000"))
	}
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(s.Port))
}

// stop 은 Go 서비스를 함께 내린다. grace 가 0 이면 진행 중 요청을 기다리지 않는다.
func stop(servers []*http.Server, grace time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	var wg sync.WaitGroup
	for _, srv := range servers {
		wg.Go(func() {
			if grace == 0 || srv.Shutdown(ctx) != nil {
				_ = srv.Close()
			}
		})
	}
	wg.Wait()
}

func exitCode(ps *os.ProcessState) int {
	if code := ps.ExitCode(); code >= 0 {
		return code
	}
	return 1 // 신호로 죽었다
}

// serviceURLEnv 는 Python server.py SERVICE_URL_ENV 와 같다: 서비스 사이 주소 env 가 없으면 루프백 주소를 채운다.
var serviceURLEnv = map[string]string{
	"GATEWAY_STATE_MANAGER_URL": "state", "GATEWAY_LOCK_MANAGER_URL": "lock", "GATEWAY_EXECUTION_ENGINE_URL": "execution",
	"GATEWAY_SECRET_MANAGER_URL": "secret", "GATEWAY_WORKSPACE_SERVICE_URL": "workspace", "GATEWAY_AUTH_SERVICE_URL": "auth",
	"GATEWAY_MIGRATION_SERVICE_URL": "migration", "AUTH_WORKSPACE_SERVICE_URL": "workspace", "EXEC_OIDC_PROVIDER_URL": "auth",
	"EXEC_WORKSPACE_SERVICE_URL": "workspace", "EXEC_SECRET_MANAGER_URL": "secret", "EXEC_LOCK_MANAGER_URL": "lock",
	"EXEC_STATE_MANAGER_URL": "state", "LOCK_WORKSPACE_SERVICE_URL": "workspace", "LOCK_AUTH_SERVICE_URL": "auth",
	"STATE_WORKSPACE_SERVICE_URL": "workspace", "STATE_AUTH_SERVICE_URL": "auth", "WS_AUTH_SERVICE_URL": "auth",
	"WS_EXECUTION_ENGINE_URL": "execution", "WS_STATE_MANAGER_URL": "state", "WS_LOCK_MANAGER_URL": "lock",
	// migration 설정에는 env 접두사가 없다
	"WORKSPACE_SERVICE_URL": "workspace", "STATE_MANAGER_URL": "state", "AUTH_SERVICE_URL": "auth",
}

func lookup(environ []string) func(string) string {
	env := map[string]string{}
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok {
			env[k] = v
		}
	}
	return func(k string) string {
		if v, ok := env[k]; ok {
			return v
		}
		for _, s := range Services {
			if serviceURLEnv[k] == s.Name {
				return "http://127.0.0.1:" + strconv.Itoa(s.Port)
			}
		}
		return ""
	}
}

func names(raw string) []string {
	var out []string
	for _, n := range strings.Split(raw, ",") {
		if n = strings.TrimSpace(n); n != "" {
			out = append(out, n)
		}
	}
	return out
}

func join(svcs []Service) string {
	out := make([]string, len(svcs))
	for i, s := range svcs {
		out[i] = s.Name
	}
	return strings.Join(out, ",")
}

func seconds(raw string, fallback int) (time.Duration, error) {
	if raw == "" {
		return time.Duration(fallback) * time.Second, nil
	}
	n, err := strconv.Atoi(raw)
	return time.Duration(n) * time.Second, err
}

func or(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
