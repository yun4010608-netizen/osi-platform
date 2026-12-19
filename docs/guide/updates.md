# 무중단으로 갱신하기

로컬 Docker Compose 구성(서버 2대·웹 2대·nginx)을 새 버전으로 바꾸는 방법이다.

```bash
deploy/compose/rolling-deploy.sh     # 실제 AWS 모드면 OSI_COMPOSE_EXTRA=docker-compose.aws.yml
```

## 순서

빌드 → 마이그레이션(옛 서버는 계속 동작) → server-1·server-2·web-1·web-2 를 한 대씩 바꾼다.

1. 바꿀 인스턴스를 lb 에서 먼저 뺀다 (nginx reload, 진행 중 요청은 그대로 끝난다).
2. 새 인스턴스를 띄우고 healthy 가 되면 다시 넣는다. healthy 가 아니면 뺀 채로 멈춘다.
3. 교체하는 동안 lb 의 API·웹을 계속 불러, 실패가 하나라도 있으면 실패로 끝낸다.

lb 자신은 한 대라(호스트 포트를 연다) 이미지·설정이 바뀔 때만 다시 만들고, 그때 잠깐 끊긴다 (실측 0.6~2초, VM 부하에
따라).

## 서버가 내려갈 때

서버는 종료 신호를 받으면 바로 내리지 않고 드레인한다. 새 Run 을 받지 않고 `/health` 는 503 을 돌려주며, 진행 중인 Run 을
`OSI_DRAIN_SECONDS`(기본 300초)까지 기다린다. 인스턴스가 죽으면 그 인스턴스가 돌리던 Run 은 다른 인스턴스가 생존 신호가
끊긴 것을 확인한 뒤(1~2분) 실패 처리하고 잠금을 푼다.

스키마를 바꾸는 변경의 배포 순서는 [DB 스키마 마이그레이션](../database-migrations.md).
