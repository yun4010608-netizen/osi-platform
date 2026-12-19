---
steps: true
beta: true
---

# 로컬에서 띄우기

서버 2대와 웹 2대를 nginx 뒤에 띄운다. 운영과 같은 구성이라, 한 대씩 바꿔도 서비스가 이어지는지까지 확인할 수 있다.

## 준비물

Docker. 서버를 고쳐 볼 때는 Go 1.27, 웹을 고쳐 볼 때는 Node 20 이 더 필요하다.

## 비밀값

```bash
cp deploy/compose/osi.env.example deploy/compose/osi.env
# 서버 이미지를 빌드하고, 그 안의 osi 로 JWT·암호화 키를 무작위로 만든다 (뒤의 값이 이긴다)
docker compose -f deploy/compose/docker-compose.yml --profile app build server-1
docker run --rm osi-platform/server:dev osi gen-secrets >> deploy/compose/osi.env
```

비밀값이 기본값이거나 형식이 틀리면 서버는 시작하지 않고 무엇이 문제인지 출력한다.

## 데이터 폴더

```bash
# OSI_DATA_DIR 로 바꿀 수 있다
mkdir -p ~/.local/share/osi-platform/{mysql,redis,rabbitmq}
```

MySQL·Valkey(Redis 호환, AOF)·RabbitMQ 데이터는 호스트의 이 폴더에 남는다. 컨테이너를 지우거나 `docker compose down -v`, Docker VM 을
초기화해도 사라지지 않는다. 폴더가 없으면 compose 가 시작하지 않는다 (빈 DB 로 잘못 뜨지 않게).

## 띄우기

```bash
docker compose -f deploy/compose/docker-compose.yml --profile app up -d --build
```

웹은 <http://127.0.0.1:3000> 이다. 화면은 같은 주소의 `/api` 로 서버를 부르므로 `localhost:3000` 으로 열어도 된다.
API 를 직접 부를 때는 <http://127.0.0.1:8000>.

AWS 는 moto 로 흉내 낸다. `aws-init` 이 `up` 할 때마다 상태 버킷과 잠금 테이블을 만든다. 실제 AWS 계정을 쓰려면
`deploy/compose/docker-compose.aws.yml` 과 [로컬과 운영(AWS)](../environments.md)을 본다.

## 첫 관리자

기본 계정은 없다. 첫 관리자는 직접 만든다.

```bash
# 비밀번호를 묻는다
docker compose -f deploy/compose/docker-compose.yml exec server-1 \
  osi admin create --username <이름> --email <메일>
```

첫 로그인 때 TOTP 를 설정한다. `--generate` 로 만들면 임시 비밀번호가 나오고, 웹에서 바꾸기 전에는 API 를 쓸 수 없다.

띄운 플랫폼 확인: 서버가 모두 준비됐는지 보고, 웹에서 그 관리자로 로그인한다.

```bash
curl -s http://127.0.0.1:8000/health
```

새 버전으로 바꾸는 방법은 [무중단으로 갱신하기](../guide/updates.md).
