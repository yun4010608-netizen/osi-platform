package execution

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// Docker 런타임 (Python execution/services/docker_client.py). docker SDK 대신 엔진 API 를 바로 부른다.
// 라이프사이클: create(저장소를 볼륨에 받고 OpenTofu 컨테이너 시작) → 완료 대기·로그 → cleanup.

const (
	containerPrefix   = "osi-run"
	installationLabel = "osi-installation"
	cleanupTimeout    = 30 * time.Second
	cloneTimeout      = 300 * time.Second
)

// defaultGitImage 는 Run 전에 저장소를 받는 이미지다 (나온 지 2주 넘은 릴리스, digest 고정).
const defaultGitImage = "alpine/git:2.52.0@sha256:4a0e72d49596a1f5d3701aeedafdadc5c0da4062be4657c7bdc4017387f591cc"

// ContainerError 는 실행 환경을 만들거나 돌리지 못한 것이다. Timeout 이면 제한 시간을 넘겼다.
type ContainerError struct {
	Msg     string
	Timeout bool
}

func (e *ContainerError) Error() string { return e.Msg }

// ContainerConfig 는 Run 컨테이너 하나다 (Python ContainerConfig).
type ContainerConfig struct {
	Image                                 string
	Command                               []string
	WorkspacePath                         string
	Env                                   map[string]*string
	CPURequest, CPULimit, MemoryRequestMB any // 조직 설정의 JSON 값 그대로 (정수·실수)
	MemoryLimitMB                         any
	TimeoutSeconds                        any // 조직 설정의 값 그대로 (메시지에 Python 처럼 찍는다)
	RunID, WorkspaceID                    string
	VCSRepoURL, VCSBranch, VCSToken       string
	IncludeSubmodules                     bool
}

// WaitResult 는 완료 대기·exec 결과다.
type WaitResult struct {
	ExitCode               int
	JobVanished            bool
	ExecStdout, ExecStderr string
}

const cloneScript = `set -eu
url="$GIT_URL"
if [ -n "${GIT_TOKEN:-}" ]; then
  url="https://x-access-token:${GIT_TOKEN}@${GIT_URL#https://}"
fi
git clone --depth 1 --single-branch --branch "$GIT_BRANCH" -- "$url" /workspace
git -C /workspace remote set-url origin "$GIT_URL"
`

// Python 원본의 `\` + 줄바꿈은 문자열 안에서 사라져 공백 넷이 남는다 (바이트까지 같게 둔다)
const submoduleScript = `if [ -n "${GIT_TOKEN:-}" ]; then
  git -C /workspace -c "url.https://x-access-token:${GIT_TOKEN}@github.com/.insteadOf=https://github.com/"     submodule update --init --recursive
else
  git -C /workspace submodule update --init --recursive
fi
`

// gitCloneSpec 은 clone 컨테이너의 (명령, 환경)이다. 주소·브랜치·토큰은 환경 변수로만 넘긴다 (명령줄·Pod spec 에 남지 않게).
func gitCloneSpec(c ContainerConfig) ([]string, map[string]*string) {
	script := cloneScript
	if c.IncludeSubmodules {
		script += submoduleScript
	}
	branch := c.VCSBranch
	if branch == "" {
		branch = "main"
	}
	str := func(s string) *string { return &s }
	// k8s 는 root 가 아닌 사용자로 받는데 /workspace 주인은 root 라 git 이 거부하지 않게 이 경로만 허용한다
	env := map[string]*string{"GIT_URL": str(c.VCSRepoURL), "GIT_BRANCH": str(branch), "GIT_TERMINAL_PROMPT": str("0"),
		"GIT_CONFIG_COUNT": str("1"), "GIT_CONFIG_KEY_0": str("safe.directory"), "GIT_CONFIG_VALUE_0": str("/workspace")}
	if c.VCSToken != "" {
		env["GIT_TOKEN"] = str(c.VCSToken)
	}
	return []string{"sh", "-c", script}, env
}

// workspaceDir 는 OpenTofu 를 돌릴 디렉토리다: 받은 저장소(/workspace) 안의 작업 디렉토리.
func workspaceDir(path string) string {
	if path == "" || path == "/workspace" {
		return "/workspace"
	}
	if sub := strings.Trim(path, "/"); sub != "" {
		return "/workspace/" + sub
	}
	return "/workspace"
}

func volumeName(runID string) string { return containerPrefix + "-" + runID + "-workspace" }

// dockerRuntime 은 Docker 엔진 API 클라이언트다 (unix:// 또는 tcp://).
type dockerRuntime struct {
	http           *http.Client
	base           string
	gitImage       string
	installationID string
}

func newDockerRuntime(host, gitImage string) (*dockerRuntime, error) {
	u, err := url.Parse(host)
	if err != nil {
		return nil, fmt.Errorf("EXEC_DOCKER_HOST: %w", err)
	}
	transport := &http.Transport{}
	base := "http://docker"
	switch u.Scheme {
	case "unix":
		path := u.Path
		transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", path)
		}
	case "tcp", "http":
		base = "http://" + u.Host
	default:
		return nil, fmt.Errorf("EXEC_DOCKER_HOST: 지원하지 않는 주소 %s", host)
	}
	if gitImage == "" {
		gitImage = defaultGitImage
	}
	return &dockerRuntime{http: &http.Client{Transport: transport}, base: base, gitImage: gitImage}, nil
}

// dockerError 는 엔진 API 의 오류 응답이다.
type dockerError struct {
	Status  int
	Message string
}

func (e *dockerError) Error() string { return fmt.Sprintf("%d: %s", e.Status, e.Message) }

func notFound(err error) bool {
	var de *dockerError
	return errors.As(err, &de) && de.Status == http.StatusNotFound
}

// do 는 요청을 보낸다. 2xx 가 아니면 dockerError. out 이 nil 이 아니면 JSON 으로 읽는다.
func (d *dockerRuntime) do(ctx context.Context, method, path string, query url.Values, body, out any) error {
	resp, err := d.open(ctx, method, path, query, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	io.Copy(io.Discard, resp.Body)
	return nil
}

func (d *dockerRuntime) open(ctx context.Context, method, path string, query url.Values, body any) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(data)
	}
	target := d.base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := d.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		var e struct{ Message string }
		data, _ := io.ReadAll(resp.Body)
		if json.Unmarshal(data, &e) != nil || e.Message == "" {
			e.Message = strings.TrimSpace(string(data))
		}
		return nil, &dockerError{resp.StatusCode, e.Message}
	}
	return resp, nil
}

func (d *dockerRuntime) labels(c ContainerConfig, role string) map[string]string {
	l := map[string]string{"osi-platform": "true", "run-id": c.RunID, "workspace-id": c.WorkspaceID, "osi-role": role}
	if d.installationID != "" {
		l[installationLabel] = d.installationID // 같은 호스트의 다른 설치본이 이 리소스를 지우지 않게
	}
	return l
}

// envList 는 docker-py 의 환경 변수 목록이다 (값이 없으면 이름만).
func envList(env map[string]*string) []string {
	out := make([]string, 0, len(env))
	for k, v := range env {
		if v == nil {
			out = append(out, k)
		} else {
			out = append(out, k+"="+*v)
		}
	}
	return out
}

// run 은 docker-py containers.run(detach=True) 다: 만들고(이미지가 없으면 받아서 다시) 시작한다.
func (d *dockerRuntime) run(ctx context.Context, name string, spec map[string]any) (string, error) {
	q := url.Values{}
	if name != "" {
		q.Set("name", name)
	}
	var created struct{ Id string }
	err := d.do(ctx, "POST", "/containers/create", q, spec, &created)
	if notFound(err) {
		if perr := d.do(ctx, "POST", "/images/create", url.Values{"fromImage": {spec["Image"].(string)}}, nil, nil); perr != nil {
			return "", perr
		}
		err = d.do(ctx, "POST", "/containers/create", q, spec, &created)
	}
	if err != nil {
		return "", err
	}
	return created.Id, d.do(ctx, "POST", "/containers/"+created.Id+"/start", nil, nil, nil)
}

// Create 는 Run 의 볼륨에 저장소를 받고 OpenTofu 컨테이너를 시작한다. 호스트 경로는 마운트하지 않는다.
func (d *dockerRuntime) Create(ctx context.Context, c ContainerConfig) (string, error) {
	name := ""
	if c.RunID != "" {
		name = containerPrefix + "-" + c.RunID
	}
	binds := []string{}
	workingDir := "/workspace"
	volume := ""
	if c.VCSRepoURL != "" {
		v, err := d.cloneIntoVolume(ctx, c)
		if err != nil {
			return "", err
		}
		volume = v
		binds = append(binds, volume+":/workspace:rw")
		workingDir = workspaceDir(c.WorkspacePath)
	}
	cpu, _ := pyNumber(c.CPULimit)
	nanoCPUs := int64(0)
	if cpu != nil {
		f, _ := cpu.Float64()
		nanoCPUs = int64(f * 1e9) // docker 는 정수만 받는다 (조직 설정의 CPU 는 실수)
	}
	memory, err := parseMemory(pyStr(c.MemoryLimitMB) + "m")
	if err != nil {
		d.removeVolume(ctx, volume, "")
		return "", &ContainerError{Msg: "Docker 컨테이너 생성 실패: " + err.Error()}
	}
	id, err := d.run(ctx, name, map[string]any{
		"Image": c.Image, "Entrypoint": c.Command, "Env": envList(c.Env), "WorkingDir": workingDir, "Labels": d.labels(c, "opentofu"),
		"HostConfig": map[string]any{"Binds": binds, "NanoCpus": nanoCPUs, "Memory": memory, "NetworkMode": "bridge"},
	})
	if err != nil {
		d.removeVolume(ctx, volume, "")
		if notFound(err) {
			return "", &ContainerError{Msg: "Docker 이미지를 찾을 수 없습니다: " + c.Image}
		}
		return "", &ContainerError{Msg: "Docker 컨테이너 생성 실패: " + err.Error()}
	}
	return id, nil
}

// parseMemory 는 docker-py parse_bytes 다 ("4096m" → 바이트).
func parseMemory(s string) (int64, error) {
	units := map[byte]int64{'b': 1, 'k': 1 << 10, 'm': 1 << 20, 'g': 1 << 30}
	unit := units[s[len(s)-1]]
	var n int64
	if _, err := fmt.Sscanf(s[:len(s)-1], "%d", &n); err != nil || fmt.Sprint(n) != s[:len(s)-1] {
		return 0, fmt.Errorf("메모리 값을 읽을 수 없습니다: %s", s)
	}
	return n * unit, nil
}

// cloneIntoVolume 은 Run 의 볼륨을 (비우고) 만들어 git 컨테이너로 저장소를 받는다. 실패하면 볼륨을 지운다.
func (d *dockerRuntime) cloneIntoVolume(ctx context.Context, c ContainerConfig) (string, error) {
	volume := volumeName(c.RunID)
	d.removeVolume(ctx, volume, "") // 실패한 이전 시도(재시도, 중간에 죽은 서버)가 남긴 볼륨
	if err := d.do(ctx, "POST", "/volumes/create", nil, map[string]any{"Name": volume, "Labels": d.labels(c, "workspace")}, nil); err != nil {
		return "", &ContainerError{Msg: "저장소 받기 컨테이너 실패: " + err.Error()}
	}
	command, env := gitCloneSpec(c)
	clone, err := d.run(ctx, "", map[string]any{
		"Image": d.gitImage, "Entrypoint": command, "Env": envList(env), "Labels": d.labels(c, "git-clone"),
		"HostConfig": map[string]any{"Binds": []string{volume + ":/workspace:rw"}, "NetworkMode": "bridge"},
	})
	fail := func(msg string) (string, error) {
		d.removeVolume(context.WithoutCancel(ctx), volume, clone)
		return "", &ContainerError{Msg: msg}
	}
	if err != nil {
		if notFound(err) {
			return fail("Docker 이미지를 찾을 수 없습니다: " + d.gitImage)
		}
		return fail("저장소 받기 컨테이너 실패: " + err.Error())
	}
	waitCtx, cancel := context.WithTimeout(ctx, cloneTimeout)
	defer cancel()
	code, err := d.wait(waitCtx, clone)
	if errors.Is(waitCtx.Err(), context.DeadlineExceeded) {
		return fail(fmt.Sprintf("저장소 받기 시간 초과 (%d초)", int(cloneTimeout.Seconds())))
	}
	if err != nil {
		return fail("저장소 받기 컨테이너 실패: " + err.Error())
	}
	if code != 0 {
		out, _ := d.logs(ctx, clone, true, true)
		if c.VCSToken != "" {
			out = strings.ReplaceAll(out, c.VCSToken, "***")
		}
		return fail(fmt.Sprintf("저장소를 받지 못했습니다 (git exit %d): %s", code, lastRunes(pyStrip(out), 500)))
	}
	d.removeContainer(ctx, clone)
	return volume, nil
}

func lastRunes(s string, n int) string {
	if c := utf8.RuneCountInString(s); c > n {
		return s[runeOffset(s, c-n):]
	}
	return s
}

func (d *dockerRuntime) wait(ctx context.Context, id string) (int, error) {
	var out struct{ StatusCode int }
	if err := d.do(ctx, "POST", "/containers/"+id+"/wait", nil, nil, &out); err != nil {
		return -1, err
	}
	return out.StatusCode, nil
}

func (d *dockerRuntime) removeContainer(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	err := d.do(ctx, "DELETE", "/containers/"+id, url.Values{"force": {"1"}}, nil, nil)
	if notFound(err) {
		return nil
	}
	return err
}

// removeVolume 은 볼륨을 지운다 (먼저 그 볼륨을 쓰는 clone 컨테이너를). 없으면 무시한다.
func (d *dockerRuntime) removeVolume(ctx context.Context, volume, clone string) error {
	if err := d.removeContainer(ctx, clone); err != nil {
		return err
	}
	if volume == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	err := d.do(ctx, "DELETE", "/volumes/"+volume, url.Values{"force": {"1"}}, nil, nil)
	if notFound(err) {
		return nil
	}
	return err
}

// WaitForCompletion 은 컨테이너가 끝나기를 기다린다. 제한 시간을 넘기면 멈추고 시간 초과 오류.
func (d *dockerRuntime) WaitForCompletion(ctx context.Context, id string, timeout any) (WaitResult, error) {
	if err := d.do(ctx, "GET", "/containers/"+id+"/json", nil, nil, nil); err != nil {
		return WaitResult{}, err
	}
	waitCtx, cancel := context.WithTimeout(ctx, seconds(timeout))
	defer cancel()
	code, err := d.wait(waitCtx, id)
	if errors.Is(waitCtx.Err(), context.DeadlineExceeded) {
		stopCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		d.do(stopCtx, "POST", "/containers/"+id+"/stop", url.Values{"t": {"10"}}, nil, nil)
		stop()
		return WaitResult{}, &ContainerError{Msg: fmt.Sprintf("컨테이너 실행 타임아웃 (%s초): %s", pyStr(timeout), short(id)), Timeout: true}
	}
	return WaitResult{ExitCode: code}, err
}

// seconds 는 JSON 값(정수·실수) 초를 기간으로 바꾼다. 수가 아니면 0 (바로 시간 초과).
func seconds(v any) time.Duration {
	n, ok := pyNumber(v)
	if !ok {
		return 0
	}
	f, _ := n.Float64()
	return time.Duration(f * float64(time.Second))
}

func short(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// logs 는 컨테이너 로그다 (stdout·stderr 를 고른다, 둘 다면 나온 순서대로).
func (d *dockerRuntime) logs(ctx context.Context, id string, stdout, stderr bool) (string, error) {
	q := url.Values{"stdout": {boolParam(stdout)}, "stderr": {boolParam(stderr)}}
	resp, err := d.open(ctx, "GET", "/containers/"+id+"/logs", q, nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	err = demux(resp.Body, func(p []byte) bool { buf.Write(p); return true })
	return strings.ToValidUTF8(buf.String(), "�"), err
}

func boolParam(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// demux 는 TTY 없는 컨테이너의 다중화 스트림(8바이트 머리 + 본문)에서 본문을 차례로 넘긴다.
func demux(r io.Reader, payload func([]byte) bool) error {
	br := bufio.NewReader(r)
	header := make([]byte, 8)
	for {
		if _, err := io.ReadFull(br, header); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		size := binary.BigEndian.Uint32(header[4:])
		data := make([]byte, size)
		if _, err := io.ReadFull(br, data); err != nil {
			return err
		}
		if !payload(data) {
			return nil
		}
	}
}

// CollectLogs 는 끝난 컨테이너의 stdout·stderr 를 따로 준다. 실패하면 빈 값.
func (d *dockerRuntime) CollectLogs(ctx context.Context, id string) (string, string) {
	out, err := d.logs(ctx, id, true, false)
	if err != nil {
		return "", ""
	}
	errOut, err := d.logs(ctx, id, false, true)
	if err != nil {
		return "", ""
	}
	return out, errOut
}

// GetLogs 는 stdout·stderr 를 합친 로그다. 실패하면 빈 값.
func (d *dockerRuntime) GetLogs(ctx context.Context, id string) (string, error) {
	out, err := d.logs(ctx, id, true, true)
	if err != nil {
		return "", nil
	}
	return out, nil
}

// StreamLogs 는 로그를 따라가며 줄마다 넘긴다 (끝 줄바꿈 포함). line 이 false 면 멈춘다.
// plan 컨테이너는 끝난 뒤에도 apply 를 기다리며 살아 있으므로 소비자가 멈추면 연결을 닫는다.
func (d *dockerRuntime) StreamLogs(ctx context.Context, id string, line func(string) bool) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	resp, err := d.open(ctx, "GET", "/containers/"+id+"/logs", url.Values{"stdout": {"1"}, "stderr": {"1"}, "follow": {"1"}}, nil)
	if err != nil {
		return nil // Python: 스트림을 시작하지 못하면 줄 없이 끝난다
	}
	defer resp.Body.Close()
	var pending []byte
	var dec utf8Stream
	stopped := false
	demux(resp.Body, func(p []byte) bool {
		pending = append(pending, dec.decode(p)...)
		for {
			i := bytes.IndexByte(pending, '\n')
			if i < 0 {
				return true
			}
			if !line(string(pending[:i+1])) {
				stopped = true
				return false
			}
			pending = pending[i+1:]
		}
	})
	if !stopped {
		if rest := append(pending, dec.flush()...); len(rest) > 0 {
			line(string(rest) + "\n")
		}
	}
	return nil
}

// utf8Stream 은 조각으로 오는 바이트를 UTF-8 로 읽는다 (글자가 조각 사이에 나뉘어도). 잘못된 바이트는 U+FFFD.
// shortcut: Python 은 조각마다 따로 decode(errors="replace") 해서, 글자가 나뉘면 U+FFFD 가 된다. 여기서는 이어 붙인다.
type utf8Stream struct{ rest []byte }

func (s *utf8Stream) decode(p []byte) []byte {
	data := append(s.rest, p...)
	cut := len(data)
	for i := len(data) - 1; i >= 0 && i >= len(data)-3; i-- {
		if utf8.RuneStart(data[i]) {
			if !utf8.FullRune(data[i:]) {
				cut = i
			}
			break
		}
	}
	s.rest = append([]byte(nil), data[cut:]...)
	return []byte(strings.ToValidUTF8(string(data[:cut]), "�"))
}

func (s *utf8Stream) flush() []byte {
	out := []byte(strings.ToValidUTF8(string(s.rest), "�"))
	s.rest = nil
	return out
}

// ExecCommand 는 실행 중인 컨테이너에서 명령을 돌린다 (승인 뒤 apply). 출력은 받는 대로 onStdout 에 넘긴다.
func (d *dockerRuntime) ExecCommand(ctx context.Context, id string, command []string, timeout time.Duration, onStdout func(string), env map[string]string) (WaitResult, error) {
	var info struct{ State struct{ Status string } }
	if err := d.do(ctx, "GET", "/containers/"+id+"/json", nil, nil, &info); err != nil {
		return WaitResult{}, &ContainerError{Msg: fmt.Sprintf("컨테이너를 찾을 수 없음: %s, error=%v", id, err)}
	}
	if info.State.Status != "running" {
		return WaitResult{}, &ContainerError{Msg: fmt.Sprintf("컨테이너가 실행 중이 아님: %s, status=%s", id, info.State.Status)}
	}
	fail := func(err error) (WaitResult, error) {
		return WaitResult{}, &ContainerError{Msg: fmt.Sprintf("Docker exec 실패: container=%s, error=%v", short(id), err)}
	}
	spec := map[string]any{"Cmd": command, "AttachStdout": true, "AttachStderr": true}
	if len(env) > 0 {
		list := make([]string, 0, len(env))
		for k, v := range env {
			list = append(list, k+"="+v)
		}
		spec["Env"] = list
	}
	var created struct{ Id string }
	if err := d.do(ctx, "POST", "/containers/"+id+"/exec", nil, spec, &created); err != nil {
		return fail(err)
	}
	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	resp, err := d.open(execCtx, "POST", "/exec/"+created.Id+"/start", nil, map[string]any{"Detach": false, "Tty": false})
	if err != nil {
		return fail(err)
	}
	var out strings.Builder
	var dec utf8Stream
	err = demux(resp.Body, func(p []byte) bool {
		chunk := string(dec.decode(p))
		out.WriteString(chunk)
		if onStdout != nil && chunk != "" {
			onStdout(chunk)
		}
		return true
	})
	resp.Body.Close()
	if err != nil {
		return fail(err)
	}
	if tail := string(dec.flush()); tail != "" {
		out.WriteString(tail)
		if onStdout != nil {
			onStdout(tail)
		}
	}
	var inspect struct{ ExitCode *int }
	if err := d.do(ctx, "GET", "/exec/"+created.Id+"/json", nil, nil, &inspect); err != nil {
		return fail(err)
	}
	code := -1
	if inspect.ExitCode != nil {
		code = *inspect.ExitCode
	}
	return WaitResult{ExitCode: code, ExecStdout: out.String()}, nil
}

// Cleanup 은 컨테이너를 멈추고 지운 뒤 그 Run 의 볼륨을 지운다 (30초 안에). 시간 초과만 오류로 올린다.
func (d *dockerRuntime) Cleanup(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, cleanupTimeout)
	defer cancel()
	var info struct {
		State  struct{ Status string }
		Config struct{ Labels map[string]string }
	}
	err := d.do(ctx, "GET", "/containers/"+id+"/json", nil, nil, &info)
	if err == nil && info.State.Status == "running" {
		err = d.do(ctx, "POST", "/containers/"+id+"/stop", url.Values{"t": {"10"}}, nil, nil)
	}
	if err == nil {
		err = d.do(ctx, "DELETE", "/containers/"+id, url.Values{"force": {"1"}}, nil, nil)
	}
	if err == nil && info.Config.Labels["run-id"] != "" {
		err = d.removeVolume(ctx, volumeName(info.Config.Labels["run-id"]), "")
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return nil // Python: 그 밖의 실패는 로그만 남긴다
}

// CleanupRun 은 run-id 라벨로 남은 컨테이너(OpenTofu·git)와 볼륨을 모두 지운다. 실패하면 오류.
func (d *dockerRuntime) CleanupRun(ctx context.Context, runID string) error {
	if runID == "" {
		return nil
	}
	filters, _ := json.Marshal(map[string][]string{"label": {"osi-platform=true", "run-id=" + runID}})
	var list []struct{ Id string }
	if err := d.do(ctx, "GET", "/containers/json", url.Values{"all": {"1"}, "filters": {string(filters)}}, nil, &list); err != nil {
		return err
	}
	for _, c := range list {
		if err := d.removeContainer(ctx, c.Id); err != nil {
			return err
		}
	}
	return d.removeVolume(ctx, volumeName(runID), "")
}

// RunResources 는 런타임에 남은 한 Run 의 리소스다: 가장 먼저 만든 시각, 이 설치본이 만든 것인지.
type RunResources struct {
	CreatedAt time.Time
	Ours      bool
}

// ListRunResources 는 osi-platform 라벨이 붙은 컨테이너·볼륨을 run-id 별로 모은다 (남은 리소스 정리).
func (d *dockerRuntime) ListRunResources(ctx context.Context) (map[string]RunResources, error) {
	found := map[string]RunResources{}
	add := func(labels map[string]string, created time.Time) {
		runID := labels["run-id"]
		if runID == "" {
			return
		}
		ours := d.installationID != "" && labels[installationLabel] == d.installationID
		if seen, ok := found[runID]; ok {
			if created.Before(seen.CreatedAt) {
				seen.CreatedAt = created
			}
			seen.Ours = seen.Ours || ours
			found[runID] = seen
			return
		}
		found[runID] = RunResources{CreatedAt: created, Ours: ours}
	}
	filters, _ := json.Marshal(map[string][]string{"label": {"osi-platform=true"}})
	var containers []struct {
		Labels  map[string]string
		Created int64
	}
	if err := d.do(ctx, "GET", "/containers/json", url.Values{"all": {"1"}, "filters": {string(filters)}}, nil, &containers); err != nil {
		return nil, err
	}
	for _, c := range containers {
		add(c.Labels, time.Unix(c.Created, 0).UTC())
	}
	var volumes struct {
		Volumes []struct {
			Labels    map[string]string
			CreatedAt string
		}
	}
	if err := d.do(ctx, "GET", "/volumes", url.Values{"filters": {string(filters)}}, nil, &volumes); err != nil {
		return nil, err
	}
	for _, v := range volumes.Volumes {
		created, err := time.Parse(time.RFC3339Nano, v.CreatedAt)
		if err != nil {
			created = time.Now().UTC()
		}
		add(v.Labels, created.UTC())
	}
	return found, nil
}
