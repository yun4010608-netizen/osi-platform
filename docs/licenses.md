# 의존성 라이선스 점검

OSI Platform 은 [Apache-2.0](../LICENSE) 이다. 이 문서는 함께 쓰는 소프트웨어의 라이선스가 쓰는 방식마다 무엇을
요구하는지 확인한 결과다 (2026-10-22 첫 점검, 2026-10-26 다시 점검: 이미지 안 OS 패키지·그대로 쓰는 서비스 이미지·
문서 사이트를 더했다). 법률 자문이 아니라 라이선스 원문을 읽은 결과다. 해석이 갈리는 곳은 그렇다고 적었다.

## 결론

| 쓰는 방식 | 걸리는 것 |
|---|---|
| 소스 공개 (이 저장소, Apache-2.0) | 없음 |
| 직접 빌드한 이미지를 자기 비공개 레지스트리(ECR 등)에 올려 자기 인프라에서 씀 | 없음 |
| 회사가 빌드해 사내 레지스트리에 올리고 사내에서 씀 | 없음. 단 외부 협력사·계열사에 이미지를 넘기면 아래 「이미지를 남에게 줄 때」 |
| 회사가 이것으로 외부 고객에게 서비스(SaaS) | 서버 쪽은 없음 (네트워크로 쓰게 하는 것은 배포가 아니다, AGPL·SSPL 의존성 없음). 브라우저로 보내는 웹 번들은 배포라서 고지 파일을 함께 낸다 (빌드가 만든다) |
| 이미지를 남에게 줌 (공개 레지스트리, 고객에게 전달) | GPL 계열 OS 패키지의 소스 제공, MPL 고지 (아래) |

근거:

- 같은 조직 안에서 복사해 쓰는 것은 배포가 아니다. GPL FAQ [#InternalDistribution](https://www.gnu.org/licenses/gpl-faq.html#InternalDistribution):
  "No, in that case the organization is just making the copies for itself." 그러나 "when the organization transfers copies
  to other organizations or individuals, that is distribution. In particular, providing copies to contractors for use off-site
  is distribution." 계열사가 "other organizations" 인지는 확인 못 함.
- 네트워크로 쓰게 하는 것은 전달(convey)이 아니다. [GPLv3](https://www.gnu.org/licenses/gpl-3.0.html) 0조: "Mere interaction with a
  user through a computer network, with no transfer of a copy, is not conveying." (AGPL 은 다르지만 쓰지 않는다. Trivy forbidden 0.)
- 브라우저로 보내는 프로그램은 배포다. GPL FAQ: "the web site contains or links to separate GPLed programs that are distributed
  to the user when they visit the web site (often written in JavaScript …)". 웹 번들은 MIT·BSD·Apache·ISC·MPL 이라
  소스 공개 의무는 없고, 저작권 고지를 함께 둔다 (MIT: "The above copyright notice and this permission notice shall be
  included in all copies or substantial portions of the Software").
- MPL-2.0 의무는 배포할 때 생긴다 ([MPL-2.0](https://www.mozilla.org/en-US/MPL/2.0/) 3.2 "If You distribute Covered Software in Executable Form…").

## 판단 기준: 다른 오픈소스는 어떻게 하나

다른 오픈소스가 같은 것을 문제없이 쓰면 우리도 쓰고 고지한다. 문제가 있어 다른 프로젝트도 바꾼 것은 뺀다.

| 구성요소 | 라이선스 | 다른 오픈소스 (원문) | 판단 |
|---|---|---|---|
| 기본 이미지의 OS 패키지 (Debian·Alpine, bash·busybox 등 GPL, Berkeley DB) | GPL·LGPL·Sleepycat 등 | Atlantis(Apache-2.0)는 `debian` 기본 이미지에 git 까지 넣어 이미지를 만든다 ([Dockerfile](https://github.com/runatlantis/atlantis/blob/main/Dockerfile)). OTF(MPL-2.0)는 `alpine` 에 git ([Dockerfile](https://github.com/leg100/otf/blob/master/Dockerfile)). Docker 공식 이미지 안내: "As with all Docker images, these likely also contain other software which may be under other licenses (such as Bash, etc from the base distribution …)" ([license-common.md](https://github.com/docker-library/docs/blob/master/.template-helpers/license-common.md)) | 쓰고 고지 (아래 「이미지를 남에게 줄 때」) |
| git (서버 이미지에 따로 설치) | GPL-2.0 (의존 패키지 31개) | 위 두 프로젝트도 넣는다 | **뺐다** — 라이선스 때문이 아니라 서버가 실행하지 않아서. 저장소는 Run 마다 따로 띄우는 clone 컨테이너가 받는다 |
| MySQL Community Server (그대로 쓰는 이미지) | GPLv2 | Gitea(MIT) 설치 문서의 compose 예: `image: docker.io/library/mysql:8` ([Install with Docker](https://docs.gitea.com/installation/install-with-docker)) | 쓴다 (별도 서비스, 고치지 않음, GPL 클라이언트 라이브러리를 링크하지 않음) |
| Redis 7.4 | RSALv2 / SSPLv1 | Terrakube(Apache-2.0) compose 가 `valkey/valkey` 를 쓴다 ([docker-compose.yml](https://github.com/terrakube-io/terrakube/blob/main/docker-compose/docker-compose.yml)) | **뺐다** — Valkey (BSD-3-Clause) |
| RabbitMQ | MPL-2.0 | OpenStack: "OpenStack supports several message queue services including RabbitMQ and Qpid" ([install guide](https://docs.openstack.org/install-guide/environment-messaging.html)) | 쓴다 |
| go-sql-driver/mysql (서버의 MySQL 드라이버) | MPL-2.0 | Gitea(MIT)·Dex·mysqld_exporter(Apache-2.0)가 이 판을 배포하고, CNCF 라이선스 예외(`exc-2019-03-11-020`)에 있다 | 쓰고 고지 |
| lunr-languages (문서 사이트 검색) | MPL-1.1 | @easyops-cn/docusaurus-search-local(MIT)이 의존한다 (`"lunr-languages": "^1.4.0"`) | 쓰고 고지 (고지 파일에 소스 위치) |
| OpenTofu (Run 이미지) | MPL-2.0 | OTF·Terrakube·Atlantis 모두 OpenTofu 를 실행한다 | 쓴다 |

## 어떻게 확인했나

- 도구: Trivy 0.75.0 (CI 와 같은 digest) `--scanners license`. 분류는 Trivy 기준
  (forbidden·restricted·reciprocal·notice·unencumbered·unknown).
- lock 파일: `apps/web/package-lock.json`, `apps/docs/package-lock.json` (`trivy fs`).
- 빌드한 이미지: `osi-platform/server`, `osi-platform/web` (`trivy image`, OS 패키지·라이브러리 모두).
- 서버(Go): 바이너리에 실제로 링크되는 모듈을 go-licenses 로 본다 (Trivy 는 go.mod 에 적힌 것을 본다).
- 그대로 쓰는 이미지: compose·kind 의 MySQL·Valkey·RabbitMQ·moto·nginx, Run 이미지 OpenTofu. Trivy 는 서버 바이너리
  (mysqld·valkey-server·tofu 등) 자체의 라이선스를 잡지 못해 각 프로젝트의 LICENSE 원문으로 확인했다.
- Trivy 가 `unknown` 으로 두거나 메타데이터가 애매한 것은 패키지에 들어 있는 라이선스 파일과 원 저장소로 직접 확인했다.
- CI 가 계속 확인한다: `scan` 작업(lock 파일)과 `images` 작업(이미지 안 라이브러리)이 restricted·forbidden 분류가
  새로 들어오면 실패한다. 받아들인 항목은 `.trivyignore.yaml` 의 `licenses` 에 경로를 좁혀 이유와 함께 둔다.
  OS 패키지는 CI 가 보지 않는다 (아래 표는 2026-10-26 수동 점검).

## 결과

### 서버 (Go 모듈)

서버는 Go 바이너리 `osi` 하나다 (`apps/server`, Apache-2.0 + Go 표준 라이브러리 BSD-3-Clause).

| 모듈 | 라이선스 |
|---|---|
| AWS SDK for Go v2·smithy-go | Apache-2.0 (안에 BSD-3-Clause 파일 셋) |
| redis/go-redis v9 | BSD-2-Clause |
| rabbitmq/amqp091-go | BSD-2-Clause |
| go-sql-driver/mysql | MPL-2.0 — 이미지를 남에게 줄 때 MPL 전문과 소스 위치를 고지한다 |
| filippo.io/edwards25519 | BSD-3-Clause |
| golang-jwt/jwt v5 | MIT |
| pquerna/otp·boombuler/barcode | Apache-2.0·MIT |
| crewjam/saml·russellhaering/goxmldsig·beevik/etree·jonboulle/clockwork | BSD-2-Clause·Apache-2.0·BSD-2-Clause·Apache-2.0 |
| golang.org/x/crypto·x/sys | BSD-3-Clause |
| xxhash·uber atomic | MIT |

- CI `go` 작업의 go-licenses 가 링크되는 모듈이 Apache-2.0·BSD·MIT·ISC·MPL-2.0 밖이면 막는다. GPL·LGPL·AGPL·BUSL 은 없다.

### 서버 이미지 OS 패키지 (distroless static, Debian 13)

기본 이미지 `gcr.io/distroless/static-debian13:nonroot` (digest 고정, 2026-12-19 확인). 셸·패키지 관리자·C 라이브러리가 없고
OS 패키지는 여섯 개뿐이다 (`/var/lib/dpkg/status.d`):

| 패키지 | 판 | 라이선스 (Debian copyright) |
|---|---|---|
| base-files | 13.8+deb13u8 | GPL-2+ |
| ca-certificates | 20250419+deb13u1 | 인증서 MPL-2.0, 스크립트 GPL-2+ |
| media-types | 13.0.0 | 따로 정한 허락 (ad-hoc) |
| netbase | 6.5 | GPL-2 |
| tzdata · tzdata-legacy | 2026f-0+deb13u1 | public domain |

- 예전 기본 이미지(python:3.12-slim — Debian 패키지 89개, 2026-12-19 실서비스 이미지에서 셈. 2026-10-26 Trivy restricted 분류 76개, Berkeley DB `libdb5.3t64` 포함)를 바꿨다.
  Berkeley DB 는 이제 서버 이미지에 없다.
- 각 패키지의 저작권 파일은 이미지 안 `/usr/share/doc/*/copyright` 에 들어 있다.

### 서버 이미지 바이너리

| 무엇 | 라이선스 | 비고 |
|---|---|---|
| OPA | Apache-2.0 | 정책 평가. 안에 MPL-2.0 Go 모듈 `hashicorp/golang-lru/v2` 가 있다. 나머지 Go 모듈은 하나씩 확인하지 않았다 |
| `osi` (서버) | Apache-2.0 + 아래 Go 모듈 | 위 「서버 (Go 모듈)」 |

### 웹 (npm)

| 범위 | notice | unencumbered | 그 밖 |
|---|---|---|---|
| 운영 의존성 186개 | 185 | 1 (tslib 0BSD) | — |
| 개발 의존성 포함 625개 | 622 | 1 | `MIT-0` (@csstools/color-helpers), `BlueOak-1.0.0` (minimatch) — 둘 다 허용형 |

### 웹 이미지 OS 패키지 (Alpine 3.24, `nginx-unprivileged`)

notice 47, reciprocal 2, restricted 25 (패키지 19개: busybox, apk-tools, musl-utils 등 GPL-2.0), unencumbered 1,
unknown 28, forbidden 0. 모두 기본 이미지에서 온다.

### 문서 사이트 (npm, 공개 배포 중)

| 범위 | notice | reciprocal | unencumbered | unknown |
|---|---|---|---|---|
| lock 파일 1188개 | 1117 | 1 — **lunr-languages 1.23.0 (MPL-1.1)**, 한국어 검색 | 4 | 63 (MIT-0 62개, sax BlueOak-1.0.0) — 모두 허용형 |

- 문서 사이트는 GitHub Pages 로 공개 배포한다. 브라우저 번들에 lunr-languages 가 들어간다.
  [MPL-1.1](https://www.mozilla.org/en-US/MPL/1.1/) 3.6 은 실행 형태로 배포할 때 "a notice stating that the Source Code version of the
  Covered Code is available" 을 요구한다. 고지 파일(아래)에 소스 위치를 적는다.

### 그대로 쓰는 서비스 이미지 (다시 빌드하지 않는다)

| 무엇 | 버전 | 라이선스 | 어디서 | 운영 설계 |
|---|---|---|---|---|
| MySQL Community Server | 8.4.13 | GPLv2 (+ 추가 허가) — [LICENSE](https://github.com/mysql/mysql-server/blob/8.4/LICENSE) "released under version 2 of the GNU General Public License (GPLv2)" | compose, kind | RDS |
| Valkey | 9.1.2 | BSD-3-Clause — [COPYING](https://github.com/valkey-io/valkey/blob/9.1.2/COPYING) | compose, kind | ElastiCache |
| RabbitMQ | 3.13.7 | MPL-2.0 — [LICENSE](https://github.com/rabbitmq/rabbitmq-server/blob/v3.13.7/LICENSE) "RabbitMQ server and its tier 1 (core) plugins source code is licensed under the MPL 2.0" | compose, kind | Amazon MQ |
| moto | 5.0.28 | Apache-2.0 | compose (S3·DynamoDB 흉내, 개발용) | 실제 AWS |
| nginx (lb) | 1.30.6 | BSD-2-Clause — [nginx.org/LICENSE](https://nginx.org/LICENSE) | compose | ALB |
| OpenTofu (Run 이미지) | 1.13.1 | MPL-2.0 | Run 마다 별도 컨테이너. EKS 는 ECR 로 미러 | 같음 |

- 서버의 MySQL 드라이버는 go-sql-driver/mysql(MPL-2.0, 순수 Go)이라 GPL 클라이언트 라이브러리를 링크하지 않는다.
- Redis 는 쓰지 않는다. 2026-10-26 까지 compose·kind 가 `redis:7-alpine`(실제 7.4.11)을 썼는데, Redis 7.4 는
  "RSALv2 or SSPLv1" 이다 ([redis.io/legal/licenses](https://redis.io/legal/licenses/)). RSALv2 의 제한 조항
  ("enabling third parties to interact with the functionality of the Software … remotely through a computer network")이
  외부 서비스(SaaS)에 걸리는지 해석이 갈려 Valkey 로 바꿨다 ([environments.md](environments.md) 「Redis 7.4 에서 Valkey 로」).

### 실행 중에 받아 쓰는 것 (저장소·이미지에 들어 있지 않다)

| 무엇 | 라이선스 | 어떻게 쓰나 |
|---|---|---|
| provider (예: hashicorp/aws) | MPL-2.0 | OpenTofu 가 Run 중에 레지스트리에서 받는다 |

## Apache-2.0 과의 관계

- **MPL-2.0** (go-sql-driver/mysql, OpenTofu, provider, RabbitMQ): 의무는 배포할 때 생긴다 (3.1 "All distribution of Covered Software in
  Source Code Form…", 3.2 "If You distribute Covered Software in Executable Form…"). 함께 배포하더라도 3.3 "You may create
  and distribute a Larger Work under terms of Your choice" — MPL 파일만 MPL 로 남는다.
- **GPL** (OS 패키지, git, MySQL): 별도 프로그램으로 실행하거나 네트워크로 붙는다. 우리 코드와 링크하지 않는다.
- **Terraform 은 쓰지 않는다.** Terraform(1.6 이후)은 BSL 1.1 이고 Additional Use Grant 가
  "offering the Licensed Work to third parties on a hosted or embedded basis in order to compete with IBM Corp.'s paid version(s)"
  를 막는다 ([hashicorp/terraform LICENSE](https://github.com/hashicorp/terraform/blob/main/LICENSE)). 이 플랫폼은 Terraform Cloud 와
  같은 종류라 그 조건에 해당할 수 있다. 기본 Run 이미지는 OpenTofu 이고, `EXEC_OPENTOFU_IMAGE` 를 Terraform 이미지로
  바꾸는 것은 운영자가 BSL 조건을 확인하고 정할 일이다.

## 고지 파일

브라우저로 보내는 번들에 든 서드파티 패키지의 이름·버전·라이선스·소스 위치·라이선스 원문을 빌드가 모은다
(`apps/web/scripts/third-party-notices.mjs`). 빌드 도구처럼 번들에 들어가지 않는 의존성은 넣지 않는다.

| 어디 | 파일 | 무엇을 모으나 |
|---|---|---|
| 웹 | `dist/THIRD-PARTY-NOTICES.txt` → `/THIRD-PARTY-NOTICES.txt` | rollup 이 청크에 그린 모듈 (`vite.config.ts`) |
| 문서 사이트 | 언어별 `THIRD-PARTY-NOTICES.txt`, 바닥글 「오픈소스 고지」 | webpack 클라이언트 빌드의 모듈 (`docusaurus.config.js`) |

## 이미지를 남에게 줄 때

지금은 서버·웹 이미지를 공개 레지스트리에 올리지 않는다 (CI 는 빌드·검사만, 배포는 자기 인프라). 이미지를 남에게
주게 되면 Docker 공식 이미지처럼 이미지에 기본 배포판의 소프트웨어가 들어 있다는 것과 각자의 라이선스를 알리고,
아래 의무를 지킨다:

- **GPL 계열 OS 패키지** (서버 이미지 3개 — base-files·ca-certificates 스크립트·netbase, 웹 이미지 19개): [GPLv2](https://www.gnu.org/licenses/gpl-2.0.txt) 3조 —
  (a) 소스를 함께 주거나 (b) 3년 유효한 서면 제안. (c) 는 "noncommercial distribution" 에만 쓸 수 있다.
  Debian·Alpine 소스 패키지를 함께 공개하는 것이 간단하다.
- **MPL-2.0 3.2**: 받는 사람에게 소스를 얻는 방법을 알린다 (go-sql-driver/mysql, OPA 안의 golang-lru).
- Apache-2.0·MIT·BSD 의 저작권 고지: OS 패키지는 `/usr/share/doc`, 웹은 고지 파일에 이미 있다. Go 모듈의 고지는 이미지를 줄 때 go-licenses 로 모은다.

## 다시 확인하기

```bash
TRIVY=aquasec/trivy:0.75.0
docker run --rm -v "$PWD":/src:ro "$TRIVY" fs --scanners license --license-full /src                 # lock 파일
docker save osi-platform/server:dev -o /tmp/server.tar
docker run --rm -v /tmp:/images:ro "$TRIVY" image --scanners license --input /images/server.tar           # OS 패키지 포함
docker run --rm -v /tmp:/images:ro "$TRIVY" image --scanners license --pkg-types library --input /images/server.tar
```
