// osi 는 서버의 진입점이다: serve(실행기 — 8개 서비스를 한 프로세스로), db·gen-secrets·admin create·healthcheck (internal/cli).
package main

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"osi/internal/auth"
	"osi/internal/cli"
	"osi/internal/execution"
	"osi/internal/gateway"
	"osi/internal/lock"
	"osi/internal/logging"
	"osi/internal/migration"
	"osi/internal/secret"
	"osi/internal/serve"
	"osi/internal/state"
	"osi/internal/workspace"
)

// ported 는 서비스다 (Python 에서 모두 옮겼다).
var ported = map[string]serve.Factory{
	"lock":      lock.New,
	"state":     state.New,
	"secret":    secret.New,
	"migration": migration.New,
	"auth":      auth.New,
	"gateway":   gateway.New,
	"execution": execution.New,
	"workspace": workspace.New,
}

const usage = `사용법: osi <명령>
  serve                     서버 (OSI_SERVICES 로 일부만 고를 수 있다, 기본 모두)
  db upgrade|current|redact-plans
                            DB 스키마 마이그레이션 (배포 전에 한 번) · 판 확인 · 저장된 plan JSON 의 민감 값 가리기
  gen-secrets               필수 비밀값을 무작위로 만들어 env 형식으로 출력
  admin create --username <아이디> --email <이메일> [--name <이름>] [--generate]
                            관리자 계정을 만든다
  healthcheck [주소]        서버 /health 확인 (컨테이너 헬스체크)`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	switch args := os.Args[2:]; os.Args[1] {
	case "serve":
		if len(args) != 0 {
			break
		}
		serveAll()
	case "db":
		os.Exit(cli.DB(args, os.Getenv, os.Stdout, os.Stderr))
	case "gen-secrets":
		os.Exit(cli.GenSecrets(os.Stdout))
	case "admin":
		if len(args) > 0 && args[0] == "create" {
			os.Exit(cli.AdminCreate(args[1:], os.Getenv, os.Stdin, os.Stdout, os.Stderr))
		}
	case "healthcheck":
		os.Exit(cli.Healthcheck(args, os.Getenv, os.Stderr))
	}
	fmt.Fprintln(os.Stderr, usage)
	os.Exit(2)
}

func serveAll() {
	// 한 대만 띄우는 로컬 편의: 시작할 때 스키마를 올린다 (여러 인스턴스 배포는 배포 전에 osi db upgrade 한 번)
	if v := strings.ToLower(os.Getenv("OSI_DB_UPGRADE_ON_START")); v == "1" || v == "true" || v == "yes" {
		if code := cli.DB([]string{"upgrade"}, os.Getenv, os.Stdout, os.Stderr); code != 0 {
			os.Exit(code)
		}
	}
	sig := make(chan os.Signal, 4)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	environ := os.Environ()
	// 모든 서비스가 Go 다. 예전 되돌리기 값(빈 OSI_GO_SERVICES = 모두 Python)은 Python 이 없어 모두 Go 로 본다
	if os.Getenv("OSI_GO_SERVICES") == "" {
		all := make([]string, 0, len(ported))
		for _, s := range serve.Services {
			all = append(all, s.Name)
		}
		environ = append(environ, "OSI_GO_SERVICES="+strings.Join(all, ","))
	}
	os.Exit(serve.Run(serve.Config{
		Environ: environ,
		Signals: sig,
		Ported:  ported,
		Stdout:  os.Stdout,
		Stderr:  os.Stderr,
		Log:     logging.New(os.Stdout, "launcher", "osi.launcher"),
	}))
}
