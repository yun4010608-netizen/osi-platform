# 문제 해결 기록

일하다 생긴 실패와 잘못 판단한 것을 **상황 → 원인 → 해결 → 재발 방지**로 남긴다. 번호(T-n)는 이어 쓴다.

## T-1. Docker VM 의 바깥 연결이 끊겨 실서비스가 AWS 에 닿지 못했다 (2026-11-27)

**상황.** 로컬 실서비스(compose, 실제 AWS)에서 10:47 UTC 부터 server-2 의 남은 잠금 정리 작업이 Go lock 서비스 호출에서
`ReadTimeout` 을 냈다. 컨테이너 안에서 STS 는 시간 초과, S3 는 47.9초 만에 응답했다. 호스트(macOS)에서는 같은 주소가 10ms 로 됐다.

**원인 (확인한 것까지).** Docker 는 Rancher Desktop 의 Lima VM 안에서 돈다. 컨테이너의 바깥 트래픽은 VM → Rancher Desktop 의
네트워크 터널(VM 의 기본 경로 192.168.5.2) → 호스트 → 인터넷으로 나간다. 그래서 호스트 네트워크가 멀쩡해도 VM 쪽이 끊길 수 있다.
VM 안에서 `ping 8.8.8.8` 은 1~3ms 로 답했지만(실제 왕복보다 짧다: 터널이 직접 답하는 것으로 보인다) TCP 443 은
1.1.1.1·AWS 모두 실패했다. 다른 경로(vznat 192.168.64.1)도 같았다. VM 은 20일째 떠 있었고, 재시작 뒤에도 load average 가
70~90(CPU 6개, 대부분 kind 클러스터와 CI 잡)이고 메모리가 거의 차서 `kswapd0` 가 돌았다. 과부하와 터널 장애의 인과는 확인하지 못했다.

**해결.** 진행 중인 Run 이 없는지 본 뒤(`runs` 의 queued·running·applying 0) 실서비스와 CI 를 drain 정책대로 멈추고
(`docker compose -p osi-platform stop`, 26초) `rdctl shutdown` → `rdctl start` 로 VM 을 다시 띄우고 컨테이너를 그대로 다시
시작했다 (다시 만들지 않는다: `docker compose start`). 실서비스가 멈춘 시간은 20:17:48~20:22:26 (KST, 4분 38초).
다시 뜬 뒤 읽기 API 45개가 모두 200 이고 배포 직후 기준과 같다(잠금 목록만 새 Run 때문에 다르다).

**재발 (같은 날).** 재시작 뒤 약 35분 만에(12:51 UTC) 다시 끊겼다. 이번에는 load 가 4 로 낮았다 — 과부하 때문이 아니다.
더 들여다본 것: 호스트의 `curl`·`nc` 는 같은 AWS IP 에 붙는데, VM 트래픽을 호스트에서 대신 내보내는 Lima `hostagent` 프로세스의
바깥 연결 10개가 `SYN_SENT`(요청은 나갔는데 응답이 안 옴)에 멈춰 있었다. 즉 회선이나 DNS(VM·호스트가 같은 IP 를 받았다)가 아니라
호스트에서 **그 프로세스(또는 VM NAT 경로)의 연결만** 막혔다. 호스트에는 VPN 클라이언트의 네트워크 확장이 켜져 있었다(연결은 끊긴 상태).
VPN 클라이언트 앱을 끈 뒤 약 25분 만에(13:29 UTC) VM 재시작 없이 돌아왔다 (`hostagent` 의 `SYN_SENT` 0, 실서비스 6/6).
확장은 그때도 켜져 있었으므로 인과는 확정하지 못했다.

**재발 방지.**
- 진단 순서: 컨테이너 안 바깥 연결 → 호스트에서 같은 IP 로 `nc -z -G 4 <ip> 443` → `lsof -n -P -p $(pgrep -f 'limactl hostagent') -a -i | grep SYN_SENT`.
  호스트는 되고 hostagent 만 `SYN_SENT` 면 호스트의 VPN·네트워크 필터를 먼저 의심한다 (VM 재시작은 임시로만 된다).
- 감시: 컨테이너 **안에서** AWS 로 나가는 연결을 본다 (호스트에서 보면 이 장애를 못 본다). 로컬은 `docker exec <server> python3 -c
  'urllib.request.urlopen("https://sts.<region>.amazonaws.com/", timeout=8)'` 로 확인한다.
- VM 자원: 실서비스와 kind 클러스터·CI·시험 프로젝트를 한 VM 에 같이 띄우면 메모리가 찬다. 시험 프로젝트는 시험이 끝나면 바로
  내린다 (`docker compose -p <시험> stop`).
- VM 을 다시 띄울 때의 부작용 (T-2): 재시작 전 떠 있던 컨테이너 목록을 적어 두고 그대로 되돌린다.

## T-2. VM 재시작 뒤 꺼 두었던 컨테이너가 켜졌다 (내 실수 포함, 2026-11-27)

**상황.** T-1 의 재시작 뒤 (1) 재시작 전에 꺼져 있던 다른 프로젝트의 kind 클러스터 노드·Keycloak 7개가 저절로 켜졌고,
(2) 내가 `docker compose -p osi-platform start` 를 하자 CRITICAL 취약점 때문에 멈춰 둔 moto(`osi-platform-aws-1`)도 켜졌다.

**원인.** (1) restart 정책 `always` 인 컨테이너는 손으로 멈췄어도 Docker 데몬이 다시 뜨면 켜진다 (`unless-stopped` 는 안 켜진다).
(2) `docker compose start` 는 서비스를 지정하지 않으면 그 프로젝트의 **모든** 멈춘 컨테이너를 켠다. 멈춰 둔 서비스가 있다는 것을 놓쳤다.

**해결.** 재시작 전에 적어 둔 목록과 비교해 켜진 것은 다시 멈추고(moto 는 바로), 꺼진 것은 켰다. 이때 다른 프로젝트 컨테이너
7개(kind osadp-poc2 3개·srelab 2개, osdp-portal-keycloak 2개)는 "재시작 전 상태로 되돌린다"는 판단으로 **묻지 않고** 멈췄다.
같은 VM 에서 다른 세션이 일하고 있었으므로(T-7) 그것이 쓰던 것일 수도 있었다 — 잘못이다.

**재발 방지.** VM 을 다시 띄우기 전에 `docker ps --format '{{.Names}}'` 를 저장하고, 다시 켤 때는 서비스 이름을 지정한다
(`docker compose -p osi-platform start mysql redis rabbitmq server-1 server-2 web-1 web-2 lb`). 끝나면 목록을 다시 비교한다.
이 저장소 밖의 컨테이너는 재부팅으로 켜졌더라도 목록과 정체(compose 프로젝트, 시작 시각, CI 여부)를 보이고 사용자에게 묻는다.

## T-3. CI parity 실패 원인을 잘못 말했다 (내 실수, 2026-11-27)

**상황.** T-1 재시작 중에 돌던 CI #66 의 parity 잡이 실패했다. 나는 로컬 비교 시험 컨테이너(`osi-parity-*`)와 "이름이 겹쳐
부딪혔다"고 말했다.

**원인.** 확인하지 않고 말했고, 고쳐 말한 것("VM 과부하로 RabbitMQ 가 `BOOT FAILED`")도 추측이었다. CI parity 잡은 워크플로의
서비스 컨테이너(이름이 다르다)를 쓰므로 이름 충돌은 아니다. 실제로는 같은 시각(11:29 UTC) **다른 Claude 세션**이 VM 재부팅 뒤
과부하(load 207)를 줄이려고 이름 규칙으로 컨테이너 18개를 멈췄고, 그 안에 이 parity 잡(TASK-447)의 컨테이너와 로컬
`osi-parity-*` 가 있었다 (그 세션이 남긴 기록). 로그의 RabbitMQ `BOOT FAILED`·MySQL unhealthy 는 그때 나왔다. 같은 실행의
go 잡은 VM 재시작으로 끊겼고, db 잡은 네트워크가 불안정할 때 uv 내려받기가 시간 초과였다.

**해결.** 정정하고, 실패한 잡만 다시 돌렸다 (Gitea `POST /repos/{owner}/{repo}/actions/runs/{run}/rerun-failed-jobs`).

**재발 방지.** 원인은 로그·설정으로 확인한 뒤에 말한다. 모르면 모른다고 한다.

## T-4. 비교 시험 하나가 실행마다 결과가 달랐다 (flaky, 2026-11-27)

**상황.** `parity/test_auth.py::test_same_responses` 가 CI #64 에서 실패했다: `/internal/users/batch` 응답에서 alice·bob 순서가
Python 과 Go 가 달랐다. 로컬에서는 통과했다.

**원인.** 두 판 모두 기본 키 순서로 읽는데, 시험 데이터의 id 가 판마다 새로 만든 무작위 UUID 라 두 판의 순서가 50% 확률로 갈린다.
동작 차이가 아니라 시험의 문제다.

**해결.** 비교 전에 username 으로 정렬한다 (#79). 팀 목록·사용자 목록 등 다른 목록 비교도 같은 방식으로.

**재발 방지.** 판마다 무작위인 값이 순서를 정하는 목록은 비교 전에 정렬한다. 새 비교 시험을 쓸 때는 두세 번 돌려 본다.

## T-5. 전환 시험의 감시가 요청 제한에 걸렸다 (내 시험 설계 실수, 2026-11-27)

**상황.** auth 를 Go → Python 으로 되돌리는 시험에서 토큰 갱신 30번이 429("요청 횟수가 제한을 초과했습니다")였다.

**원인.** gateway 는 `/api/v1/auth/token/refresh` 를 IP 당 1분 30번으로 막는다 (`gateway/middleware/rate_limit.py`, Redis
sliding window). 감시가 한 바퀴에 갱신을 두 번 하고 바퀴 간격이 짧아 분당 30번을 넘었다. 제한이 맞게 동작한 것이다.

**해결.** 바퀴 간격을 4.5초로 늘려 다시 돌렸다: Python → Go → Python 동안 로그인·갱신·`/me`·이어 온 세션 갱신 실패 0.

**재발 방지.** 부하를 거는 감시는 gateway 의 요청 제한(로그인 실패 5분 10번, 갱신 1분 30번, API 토큰 1분 1000번) 아래로 짠다.

## T-6. lb 가 인스턴스를 넣는 순간 keep-alive 연결 하나가 끊겼다 (2026-11-27, 열림)

**상황.** T-5 의 시험에서 마지막 인스턴스를 lb 에 다시 넣는 순간(21:04:12) keep-alive 로 재사용하던 연결의 요청 하나가
응답 없이 끊겼다 (`RemoteProtocolError: Server disconnected without sending a response`). rolling-deploy 의 감시
(매번 새 연결로 `curl`)는 이것을 잡지 못한다.

**원인 (추정, 확인 전).** lb 는 인스턴스를 빼고 넣을 때 `nginx -s reload` 를 한다. 예전 worker 는 쉬고 있는 keep-alive 연결을
닫는데, 클라이언트가 그 순간 같은 연결로 요청을 보내면 경합이 난다.

**근거 더함 (2026-11-28, 실서비스 배포).** 롤링 배포(서버 2대·웹 2대) 동안 keep-alive 연결 하나로 0.5초마다 `/health` 와
`/api/v1/org` 를 불렀다 (재시도 없는 `http.client`). 성공 952, 끊김 8 이었고, 끊긴 8번은 lb reload 8번(4대 × 빼기·넣기)과
시각이 같았다. 모두 reload 뒤 쉬던 연결로 보낸 첫 요청이다 (`RemoteDisconnected`). 같은 동안 새 연결을 쓰는 rolling-deploy 감시는
성공 324, 실패 0. reload 가 쉬던 클라이언트 연결을 닫는다는 것은 맞다.

**해결.** 아직 없다. 브라우저는 재사용한 연결이 응답 전에 끊기면 대개 다시 보낸다.

**재발 방지 (할 일).** rolling-deploy 감시에 keep-alive 연결을 쓰는 감시를 더하고, nginx 의 keep-alive 설정과 클라이언트 재시도
중 무엇으로 막을지 정한다.

## T-7. 두 세션이 같은 Docker VM 을 동시에 만졌다 (2026-11-27)

**상황.** 이 세션이 사용자 승인으로 VM 을 다시 띄운(T-1) 직후, 다른 Claude 세션이 재부팅과 과부하를 보고 컨테이너 18개를
멈췄고(T-3), 이 세션은 재부팅으로 켜진 컨테이너 7개를 멈췄다(T-2). 서로 상대가 무엇을 하는지 몰랐다.

**원인.** 실서비스·CI·시험 프로젝트·다른 프로젝트가 한 Docker VM 을 같이 쓰는데, VM 전체에 영향을 주는 작업(재시작, 일괄 정지)을
세션끼리 알리지 않았다.

**해결.** 사후에 기록으로 알았다. 이 세션이 다시 켠 컨테이너가 2분 만에 멈춘 이유가 이것이었다.

**재발 방지.** VM 재시작·여러 컨테이너 정지처럼 VM 전체에 미치는 작업 전에는 다른 세션이 돌고 있는지 보고(`ListAgents`),
사용자에게 영향 범위를 말하고 묻는다. 멈춘 것·켠 것은 바로 기록한다.

## T-8. 로컬 비교 시험이 CI parity 를 느리게 해 main 이 실패했다 (내 실수, 2026-11-28)

**상황.** main `d4b19f3`(문서만 바꾼 커밋)의 CI parity 잡이 시간 초과 6건으로 실패했다 (auth·lock·state 시험의 `httpx.ReadTimeout`).
잡은 평소 2분인데 18분 걸렸다. 바로 앞 커밋 `33d9975` 는 같은 잡이 통과했다.

**원인.** 같은 시각(01:10~01:28 UTC)에 이 세션이 같은 Docker VM 에서 로컬 parity 를 돌렸다. gateway 쌍 5개와 서비스 전부를 띄우고
수백 개 요청을 보내, CI 잡과 CPU 를 나눠 썼다. 코드 문제가 아니다.

**해결.** 실행이 끝난 뒤 실패한 잡만 다시 돌렸다 (`POST /repos/owen/osi-platform/actions/runs/72/rerun-failed-jobs`).

**재발 방지.** 로컬 parity 는 CI 에서 parity 잡이 돌지 않을 때만 돌린다 (Gitea `actions/runs/{run}/jobs` 로 먼저 본다).
CI 시간 초과 실패는 같은 시각에 VM 에서 무엇이 돌았는지부터 본다 (T-3 과 같은 교훈).

## T-9. 시험 이미지를 빌드하다 Docker VM 디스크가 가득 찼다 (내 실수, 2026-11-28)

**상황.** 시험 프로젝트에 `rolling-deploy.sh` 를 돌리는 동안 새 웹 컨테이너가 `mkdir() "/tmp/proxy_temp" failed (28: No space
left on device)` 로 뜨지 못했다. VM 데이터 디스크(`/mnt/data`, 98GB)가 100%, 남은 공간 77MB 였다. 실서비스·CI 가 같은 디스크를 쓴다.

**원인.** 이미지 151개(63GB)·볼륨(30GB)·빌드 캐시(27GB)로 이미 거의 차 있었는데, 이 세션이 서버 이미지를 두 번, 웹 이미지를
한 번 더 빌드했다. 빌드 전에 남은 공간을 보지 않았다.

**해결.** 쓰지 않는 빌드 캐시만 지웠다 (`docker builder prune -f`, 4.7GB). 95% 로 내려왔고 실서비스는 내내 healthy 였다.
볼륨과 이름 붙은 이미지(되돌리기용 태그 포함)는 건드리지 않았다. 시험 웹 인스턴스는 다시 만들어 lb 에 넣었다.

**재발 방지.** 이미지를 빌드하기 전에 `rdctl shell df -h /mnt/data` 로 남은 공간을 본다 (10GB 아래면 먼저 사용자에게 정리할
것을 묻는다). 시험이 끝나면 시험 이미지·컨테이너를 지운다.

## T-10. 웹 화면이 안내하는 CLI 연결이 init 부터 안 됐다 (2026-11-28)

**상황.** 계정 화면은 `cloud { hostname = ... }` 블록으로 CLI 를 붙이라고 안내한다. 실제 OpenTofu CLI 1.13.1 로 해 보니
`cloud` 블록은 `tofu init` 에서 "Unsupported cloud backend version" 으로 멈췄고, `backend "remote"` 로도 `state push` 가
"Invalid OpenTofu version: malformed version" 으로 멈췄다. 원격 plan 은 "Failed to retrieve logs: resource not found" 였다.
Python gateway 때부터 있던 것이고, 6단계에서 Go 로 옮길 때 같게 옮겼다 (비교 시험은 Python 과 같은지만 본다).

**원인.** TFC 호환 API(`/api/v2`)를 실제 CLI 로 끝까지 돌려 본 적이 없었다. 한 겹을 고치면 다음 겹이 나왔다.

- ping 응답에 `TFP-API-Version` 헤더가 없었다. go-tfe 는 이것을 서버 API 버전으로 읽고, `cloud` 블록은 2.5 이상만 받는다.
- 워크스페이스 응답에 `terraform-version` 이 없었다. CLI 는 state push 전에 이것을 제 버전과 맞춰 본다.
- 잠금 경로가 TFC 와 달랐다 (`/workspaces/{id}/lock`, CLI 는 `/workspaces/{id}/actions/lock`). 잠금이 한 번도 잡히지 않았다.
- state 업로드가 state 서비스에 `{"serial", "state"}` 로 감싼 본문을 보냈다. state 서비스는 본문을 그대로 tfstate 로 저장한다.
  state 가 없을 때의 오류 문구도 TFE 와 달라, `cloud` 블록의 업로드(go-tfe `StateVersions.Upload`)가 예전 방식으로 다시
  보내지 못했다.
- `cloud` 블록의 `tofu output` 이 부르는 `current-state-version-outputs` 가 없었다.
- plan 조회가 execution 에 `GET /api/v1/runs/{id}` 를 물었는데 execution 에는 그 경로가 없다 (Run 은 workspace 서비스에 있다).
- workspace 서비스의 오류 꼴(`{"error": {"message"}}`)을 읽지 못해 이유 대신 "bad request" 를 보였다.
- 원격 plan 은 고쳐도 맞게 돌 수 없었다: 올린 설정은 버리고 VCS 코드로 돌고, CLI plan 이 승인 대기 Run 이 된다.

**해결.** 위를 Python·Go 에서 함께 고쳤다. 올린 설정으로 도는 Run 은 이유를 적어 422 로 거절한다 (CLI 원격 실행은
개발 기록 「미룬 일」). 시험 프로젝트(서버 2대)에서 `cloud`·`remote` 두 백엔드로 init·state pull·push·output·
plan(거절)·버전 불일치(거절, `-ignore-remote-version` 으로 통과)를 gateway 가 Python 만·Go 만·섞인 때 돌려 출력이 모두 같았고,
저장된 tfstate 가 CLI 가 받은 것과 같았다.

**재발 방지.** TFC 호환 API 를 바꾸면 비교 시험만으로 끝내지 않고 실제 CLI 로 화면이 안내하는 설정(`cloud` 블록)부터 끝까지
돌린다 (init → state push → state pull → output → plan). 비교 시험은 두 판이 같은지만 보고, 둘 다 틀린 것은 잡지 못한다.

## T-11. 동시에 온 토큰 갱신 하나가 가끔 401 을 받았다 (2026-11-28)

**상황.** 로컬 전체 비교 시험에서 `parity/test_auth.py::test_go_rotates_a_refresh_token_once_under_concurrency` 가 한 번 실패했다:
같은 리프레시 쿠키로 동시에 보낸 갱신 8개 중 하나가 401 이었다. CI 에서는 통과해 왔다. 실서비스 auth 는 Go 라, 탭 여러 개가
같은 순간에 갱신하면 그 탭이 로그아웃될 수 있다.

**원인.** Go auth 의 조건부 회전은 이긴 요청이 ① 옛 토큰을 블랙리스트에 넣고(`SET NX`) ② 유예 캐시(`token_grace:`)를 쓴다.
진 요청(①에서 진 것)은 캐시를 2초까지 기다리지만, 핸들러 맨 앞의 블랙리스트 검사는 기다리지 않았다. ①과 ② 사이에 들어온
요청은 블랙리스트에는 있는데 캐시는 아직 없어 바로 401 을 받았다. 로컬은 시험 프로젝트와 비교 시험이 같은 VM 에서 돌아
그 틈이 넓어졌다.

**해결.** 이긴 요청은 블랙리스트 값을 `rotating` 으로 넣고, 캐시를 쓴 뒤 `"1"` 로 바꾼다 (`KEEPTTL`). 맨 앞 검사는 값이
`rotating` 이면 캐시를 기다리고, `"1"`(회전 끝, 로그아웃)이면 전처럼 기다리지 않는다. Go 단위 테스트가 그 틈을 그대로 만든다
(예전 코드에서 401, 고친 코드에서 캐시 결과).

**재발 방지.** 조건부 쓰기로 한 요청만 이기게 할 때는, 이긴 쪽이 결과를 남기기 전 틈에 다른 경로(앞선 검사)로 들어오는 요청도
따진다. 가끔 실패하는 동시성 시험은 흔들림으로 넘기기 전에 코드의 틈을 먼저 찾는다.

## T-12. CI 에서 nginx.org DNS 조회가 한 번 실패했는데 web 이미지가 옛 nginx 로 빌드됐다 (2026-12-04)

**상황.** #101 의 CI images 잡이 Trivy 에서 실패했다: web 이미지의 nginx 가 1.30.6-r1 이라 CRITICAL 4개·HIGH 2개
(1.30.7-r0 에서 고침). 빌드 로그에 `WARNING: fetching https://nginx.org/... DNS: no address for host` 가 있었고 단계는 성공했다.
images 잡만 다시 돌려도 같은 결과였다.

**원인.** apk-tools 3 의 `apk add` 는 저장소에 닿지 못해도 경고만 내고 0 으로 끝난다 (`apk upgrade` 는 99). 기준 이미지의
world 가 `nginx=1.30.6-r1` 로 판을 고정해 두어 add 가 새 판을 찾지 못하면 그대로 남는다. 보안 패치 단계의 캐시 키는 날짜
(`SECURITY_UPDATES`)라 같은 날 다시 돌리면 실패한 빌드의 층을 그대로 쓴다. 배포(`rolling-deploy.sh`)는 CI 와 같은 Docker 에서
빌드하고 이미지 검사가 없어, 그날 배포했다면 이 nginx 가 실서비스에 나갔다. server 이미지의 `apt-get update` 도 저장소를
받지 못하면 0 으로 끝나 보안 패치를 건너뛴다.

**해결.** web: `apk add --no-cache -X <nginx 저장소>` 로 판 고정만 풀고 `apk upgrade --no-cache -X <nginx 저장소>` 가 올린다
(닿지 못하면 99 로 빌드 실패). add·upgrade 의 저장소가 각각 닿음/못 닿음인 네 경우를 컨테이너에서 확인했다. 처음 고친
`apk update` 먼저 + 캐시를 쓰는 add 는 Trivy 설정 규칙 DS-0025(`--no-cache` 없음)에 걸려 바꿨다. server:
`apt-get -o APT::Update::Error-Mode=any update` (없는 저장소로 100).

**재발 방지.** 패키지 관리자가 저장소 실패를 경고로 넘기는지 확인하고 빌드가 실패하게 쓴다. CI 이미지 검사가 실패하면
배포 빌드도 같은 캐시를 쓴다고 보고, 원인을 고치기 전에는 배포하지 않는다. Dockerfile 을 고치면 CI 와 같은 Trivy 이미지로
설정 검사까지 로컬에서 돌린다.

## T-13. Mac 이 잠들어 CI 가 멈췄다 (2026-12-04)

**상황.** main CI 107 에서 parity 시간 초과·docs `ECONNRESET`·scan DB 내려받기 실패가 한꺼번에 났다. 같은 날 밤 #101 의
CI 115 는 go 잡이 다음 날 아침까지 진행하지 않았다.

**원인.** 러너와 Docker VM 이 Mac 에서 돈다. 배터리 전원에서 덮개를 닫으면 Mac 이 잠들고 VM 도 멈춘다. `pmset -g log` 의
Sleep/Wake 기록이 실패 시각과 맞았다.

**해결.** 실패한 잡은 `rerun-failed-jobs` 로 다시 돌렸다. 멈춘 잡은 깨어난 뒤 이어서 돌았다.

**재발 방지.** 긴 CI 는 AC 전원에서 돌린다. 여러 잡이 네트워크·시간 초과로 한꺼번에 실패하면 코드보다 먼저 `pmset -g log` 로
잠들었는지 본다.

**재발 (2026-12-17, #118 의 CI 155).** `caffeinate -i` 를 걸었는데도 덮개를 닫자 잠들었다 (`caffeinate -i` 는 유휴 잠자기만 막고
덮개 닫힘은 막지 못한다). parity 잡이 4시간 56분 걸렸고, gateway 의 토큰 갱신 횟수 제한 시험이 한 판의 32번 요청 사이에 잠들어
1분 창이 지나 31번째가 429 대신 200 을 받았다. 코드와 상관없어 실패한 잡만 다시 돌렸다. CI 를 기다리는 동안은 덮개를 열어 둔다.

**재발 (2026-12-19, #124 의 CI 171).** 01:46 에 배터리로 덮개를 닫아 12:22 까지 잠들었다 (DarkWake 만). parity 잡의 Go 빌드가 48분,
opa 내려받기가 한 시간 걸리다 `curl: (18) Transferred a partial file` 로 끝났다. 깨어난 뒤 VM 안에서 같은 파일을 7초에 받았다.
CI 를 밤새 돌려 둘 때도 AC 전원·덮개 열림이 필요하다고 작업을 넘길 때 함께 말한다.

## T-14. Go 잠금 서비스가 역할 자격 증명이 만료되는 순간에 ExpiredTokenException 을 받았다 (2026-12-05)

**상황.** Go 실행 엔진을 켠 배포(#101) 뒤 서버마다 15분에 한 번꼴로 lock-manager 가 `요청 처리 실패` 를 남겼다:
DynamoDB Scan 400 `ExpiredTokenException`. 실행 엔진 정리 작업이 부르는 `GET /api/v1/locks` 의 첫 시도였고, 다시 시도하면
성공했다. 그 밖의 잠금·상태 조회는 정상이었다.

**원인.** `assume_role` 모드의 둘째 단계 `AssumeRole` 이 Go SDK 기본 15분 세션이었고(boto3 는 STS 기본 1시간), 자격 증명 캐시가
만료 시각까지 썼다(`ExpiryWindow` 0, botocore 는 만료 10~15분 전에 새로 받는다). 컨테이너 시계가 AWS 보다 1~2초 늦어
(STS 응답 `Date` 로 측정) 만료 직전 요청을 AWS 가 거절했다. 정리 작업이 15분마다 돌아 매번 그 순간에 걸렸다. 2단계(lock)부터
있던 결함이 실행 엔진을 Go 로 바꾸며 드러났다. 사용자 요청도 그 1~2초에 오면 같은 500 을 받는다 (state 도 같은 설정).

**해결.** `internal/awsconf`: `AssumeRole` 세션 1시간, 두 캐시 모두 만료 10분 전부터 새로 받는다. 가짜 STS 테스트가 예전
코드에서 `DurationSeconds=900`·한 번만 받음, 고친 코드에서 3600·다시 받음을 확인한다.

**재발 방지.** Python 에서 Go 로 옮길 때 SDK 기본값(세션 길이, 갱신 시점, 재시도)이 boto3 와 같은지 따로 확인한다. 배포 뒤
오류 로그는 배포 직후 한 번으로 끝내지 않고 자격 증명 수명(1시간)이 지난 뒤 다시 본다.

## T-15. 로컬에서 돌린 Python 테스트가 실서비스 Redis 에 키를 썼다 (내 실수, 2026-12-05)

**상황.** 세션 끊기(사용자 토큰 버전)를 만들고 `pytest tests/auth tests/gateway` 를 돌리자 gateway 테스트 7개가 401 로 실패했다.
실서비스 Redis(`osi-platform-redis-1`)에 `user_token_version:<시험용 @example.com 주소>` 키 5개가 생겨 있었다.

**원인.** Python 서비스 설정의 기본 Redis 주소가 `redis://localhost:6379` 인데, 이 Mac 에서는 그 포트가 실서비스 Redis 다
(compose 가 루프백에 연다). CI 의 server 잡에는 Redis 가 없어 테스트가 "Redis 없음"으로 돌았지만, 로컬에서는 같은 테스트가
실서비스에 썼다. 관리자 라우트 시험이 새로 넣은 세션 끊기를 부르며 키를 만들었다. 이 위험은 그 전부터 있었다 (로그아웃
블랙리스트 등은 TTL 이 있어 드러나지 않았다). 실서비스 MySQL·RabbitMQ 도 루프백에 열려 있지만 비밀번호가 달라 붙지 못한다.

**해결.** 키 5개가 실사용자 이메일과 겹치지 않는 것을 확인하고 지웠다 (배포된 코드는 이 키를 읽지 않아 영향은 없었다).
`apps/server/tests/conftest.py` 가 서비스마다 `*_REDIS_URL` 기본값을 닿지 않는 주소(`redis://127.0.0.1:1/0`)로 바꾼다 — CI 와
같은 "Redis 없음". 그 뒤 전체 테스트(2,851)를 돌린 뒤에도 실서비스에 키가 생기지 않았다.

**재발 방지.** 테스트가 쓰는 기본 주소가 이 Mac 의 실서비스 포트와 겹치는지 본다. 실서비스와 같은 기계에서 테스트를 돌릴
때는 실서비스 저장소의 키 수를 전후로 비교한다.

## T-16. 배포 빌드와 main CI 가 겹쳐 Docker VM 디스크가 가득 찼다 (내 실수, 2026-12-05)

**상황.** #104 를 병합하고 바로 실서비스 롤링 배포를 했다. 병합으로 도는 main CI 와 배포 빌드가 겹쳐 VM 데이터 디스크 여유가
3.4G 에서 0 (100%) 이 됐다. 실서비스 MySQL·Redis·RabbitMQ 는 쓰기 오류 없이 healthy 였다 (Redis AOF 쓰기 `ok`).

**원인.** 여유가 5GB 아래였는데 배포 빌드(새 이미지 층)와 CI(비교 시험 컨테이너·이미지 빌드)를 같이 돌렸다. T-9 의 규칙(빌드 전에 본다)은
지켰지만 같이 도는 CI 를 세지 않았다.

**해결.** 사용자 승인으로 CI 잡 컨테이너를 지우고 MySQL 롤백 태그(1.1GB)를 지웠다. 이어서 승인을 받아 다른 프로젝트의 안 쓰는
이미지 20개(3.3GB)와 안 쓰는 Trivy 캐시 볼륨 두 개(3.5GB)를 지웠다. Gitea API 에는 실행 취소가 없다(웹 경로는 로그인 필요). CI 잡은
대부분 컨테이너 러너가 돌려 launchd 러너만 내려서는 CI 가 멈추지 않는다.

**재발 방지.** 여유가 5GB 아래면 병합 뒤 main CI 가 끝난 다음 배포한다. 배포·로컬 시험 전에 여유와 같이 도는 CI 를 함께 본다.

## T-17. 실행 엔진 시험이 CI 에서 가끔 실패했다 — plan 출력이 누가 먼저 완료를 아느냐에 따라 달랐다 (2026-12-06)

**상황.** #106 병합 뒤 main CI 127 의 go 잡이 `TestPlanWithChangesKeepsContainerAndLock` 에서 실패했다. PR CI 와 로컬(40번)에서는 통과했다.
실패한 출력은 내용이 같고 끝 줄바꿈만 없었다.

**원인.** plan 완료는 로그 스트림(Redis 에 줄마다 쓰며 마커를 본다)과 폴링(센티넬·로그 스냅샷·Redis) 중 먼저 아는 쪽이 알린다. 폴링이 먼저
알면 Redis 로그에 아직 마커가 없어 출력을 스냅샷(컨테이너 로그를 모은 것, 형식이 다르다)으로 바꿨고, 함수가 끝나며 스트림이 끊겨 SSE 가
읽는 Redis 로그 끝이 빠질 수 있었다. 느린 CI(`-race`)에서 폴링이 이겼다.

**해결.** 폴링이 먼저 알았으면 스트림이 마커까지 쓰기를 최대 5초 기다리고, 그래도 없을 때만 스냅샷을 쓴다. 스트림이 먼저 끝나도 Redis 로그에
마커가 있으면 다시 모으지 않는다. 시험이 두 순서를 모두 만든다 (예전 코드에서 '폴링이 먼저' 가 늘 실패). 처음에는 원인을 스트림 쪽으로 잘못
짚어 그쪽만 고쳤는데, 그 경로를 만드는 시험이 예전 코드에서도 통과해 틀렸음을 알았다.

**재발 방지.** 가끔 실패하는 시험은 다시 돌리기 전에 실패한 값으로 어떤 경로를 탔는지 거꾸로 따라가고, 그 경로를 늘 만드는 시험을 먼저 만들어
예전 코드에서 실패하는지 본다 (T-11 과 같다).

## T-18. CI 의 RabbitMQ 서비스가 뜨지 못했다 — 헬스체크가 쿠키를 먼저 만들었다 (2026-12-12)

**상황.** PR #112 의 CI 141 에서 parity 잡이 시험 전에 끝났다: `the service 'rabbitmq' is unhealthy: Failed to connect and
authenticate ... in 60000 ms`. RabbitMQ 로그에 `Error when reading /var/lib/rabbitmq/.erlang.cookie: eacces`. 잡만 다시 돌려도 같았다.
1시간 반 전의 main CI 140 은 같은 이미지(digest 고정)로 통과했다. 그 사이 다른 프로젝트(kind 클러스터·Jenkins 등)가 같은 VM 에서 돌아
load 평균이 약 40(코어 6개)이었다.

**원인.** 공식 이미지는 root 로 시작해 시작 스크립트가 `/var/lib/rabbitmq` 의 소유자를 rabbitmq 로 바꾼 뒤 서버를 rabbitmq 사용자로
띄운다. Erlang 쿠키는 서버가 처음 뜰 때 만든다. 헬스체크 `rabbitmq-diagnostics -q ping` 은 root 로 돌고 `HOME=/var/lib/rabbitmq` 라,
쿠키가 아직 없으면 자기가 만든다 (root 소유, 0400). 부하가 높아 서버 시작이 늦으면 첫 헬스체크(시작 5초 뒤)가 먼저 쿠키를 만들고,
서버는 그 파일을 읽지 못해 죽는다. 시험 컨테이너에서 서버보다 먼저 같은 명령을 돌려 root 소유 쿠키가 생기고 컨테이너가 죽는 것을 재현했다.
CI 는 서비스 컨테이너마다 새 볼륨이라 부하가 높을 때마다 걸린다.

**해결.** CI 헬스체크를 `test -f /var/lib/rabbitmq/.erlang.cookie && rabbitmq-diagnostics -q ping` 로 — 서버가 쿠키를 만든 뒤에만 돈다.

**실서비스.** 실서비스 RabbitMQ 의 쿠키도 root 소유였지만, 재시작하면 시작 스크립트가 소유자를 rabbitmq 로 고쳐 문제없다 (볼륨에 쿠키가
이미 있으니 경쟁도 없다). kind 매니페스트(`deploy/k8s/overlays/kind/deps.yaml`)의 준비 확인도 같이 고쳤다. compose(`deploy/compose/docker-compose.yml`)도
같은 모양이라 **새 볼륨으로 처음 띄울 때만** 같은 일이 날 수 있는데, 헬스체크를 바꾸면 다음 `docker compose up` 에서 RabbitMQ 가 다시
만들어져 잠깐 끊기므로 다음 RabbitMQ 교체 때 함께 고친다 (2026-12-12 사용자 결정).

**재발 방지.** 서비스 컨테이너 헬스체크가 그 서비스의 상태 파일을 만들지 않는지 본다. 같은 CI 실패가 되풀이되면 잡을 다시 돌리기 전에
서비스 로그부터 본다 (이번에는 부하 탓으로 보고 한 번 다시 돌렸다가 같은 오류를 봤다).

## T-19. 같은 날 VM 메모리가 바닥나 Gitea 가 멈추고 실행 엔진 시험이 깨졌다 (2026-12-12)

**상황.** 16시쯤 Gitea API 가 응답하지 않았다 (시간 초과). VM load 평균이 150, 가용 메모리 1GB 미만, `kswapd` 가 돌고 CPU 의 79% 가
시스템 시간이었다. 실서비스는 응답했다. 같은 시간대 main CI 143 의 go 잡에서 `TestStreamApplyFollowsRedis` 가 실패했다
(apply 로그 첫 줄을 빠뜨림).

**원인.** 메모리: 다른 프로젝트의 kind 클러스터(약 2GB)·Jenkins 등, 도는 CI parity 잡(약 2.2GB), 놀고 있던 로컬 비교 시험 인프라
(`osi-parity-*`, 약 1.1GB)가 겹쳤다. 시험: apply 단계 스트림은 접속한 때까지 쌓인 로그를 건너뛰는데(Python 과 같은 동작), 시험은
"30ms 안에 접속한다" 고 두고 그 뒤에 apply 로그를 썼다. VM 이 느려 접속이 늦자 그 로그가 건너뛸 부분에 들어갔다.

**해결.** 사용자 승인으로 로컬 비교 시험 인프라 4개를 멈췄다 (가용 메모리 4GB, load 5). 비교 시험을 돌릴 때만 켠다 — moto 는
메모리에만 두므로 켠 뒤 `uv run python scripts/seed_local_aws.py --endpoint http://127.0.0.1:15000` 로 버킷·테이블을 다시 만든다.
시험은 시간 대신 스트림의 진행(가짜 저장소 조회 횟수)을 보고 apply 로그를 쓴다. Redis 명령 수로 보려던 첫 시도는 연결 인사(HELLO)도
세어 늘 실패했다.

**재발 방지.** 쓰지 않는 상주 컨테이너는 멈춰 둔다. 시험이 "몇 ms 안에" 를 가정하지 않고, 기다릴 사건을 직접 본다.


## T-20. Python 비교 시험을 지우자 통합 시험 하나가 실패했다 — 앞 시험이 남긴 호출에 기대고 있었다 (2026-12-19)

**상황.** Python 을 지운 #124 의 CI 171 parity 잡에서 `TestLockUsesServiceTokenChain` 이 "service-token 호출이 1 개" 로 실패했다
(2개 이상이어야 한다). 같은 시험이 #123 까지는 통과했다.

**원인.** lock·state 서비스는 AWS 자격 증명 캐시가 서비스마다 따로라, 처음 AWS 를 부를 때 가짜 auth 에서 서비스 토큰을 하나씩 받는다.
예전에는 Python 비교 시험(pytest)이 먼저 돌며 두 서비스 모두 AWS 를 부른 기록을 남겼다. Python 을 지우자 Go 시험만 돌았고,
파일 순서상 lock 시험이 state 시험보다 먼저라 그 시점에는 state 가 아직 AWS 를 부르지 않았다.

**해결.** 시험이 state 상태 조회와 lock 목록 조회를 직접 한 번씩 부른 뒤 호출 수를 센다. 빈 인프라에서 그 시험 하나만 돌려도 통과했다.

**재발 방지.** 통합 시험은 자기가 확인할 호출·자료를 스스로 만든다. 다른 시험이 먼저 돌았다는 가정에 기대지 않는다
(`OSI_ITEST_ARGS=-test.run=<시험>` 으로 하나만 돌려 본다).
