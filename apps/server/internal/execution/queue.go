package execution

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/redis/go-redis/v9"

	"osi/internal/pyjson"
)

// Run 큐 (Python execution/services/queue_manager.py). Python·Go 실행 엔진이 같은 큐와 Redis 키를 함께 쓴다.
//
//   - RabbitMQ: exchange run_exchange(direct) → run_queue (인자 없이 선언: 인자가 다르면 406), 라우팅 키 run, 영속 메시지, prefetch 1
//   - Redis: active_runs(run→workspace)·active_run_owners(run→인스턴스)는 Lua 로 함께 쓰고(전역 동시 실행 수·중복 막기),
//     run_meta:{run}(Run 을 만든 쪽이 큐보다 먼저 쓴다), run_cancelled:{run}, pending_workspaces, exec_instance:{인스턴스}(생존 신호)
//
// Python 은 메시지를 처리 전에 ack 해서 꺼낸 뒤 인스턴스가 죽으면 Run 이 사라졌다. Go 는 활성 등록과 DB 상태 선점 뒤에 ack 한다.
// 잠긴 워크스페이스의 Run 은 메모리에서 5초 기다리지 않고 run_queue.retry(TTL 5초, 지나면 run_exchange 로)에 둔다 (인스턴스가 죽어도 남는다).

const (
	runExchange       = "run_exchange"
	runQueueName      = "run_queue"
	runRetryQueue     = "run_queue.retry"
	runRetryAfter     = 5 * time.Second
	keyActive         = "active_runs"
	keyActiveOwners   = "active_run_owners"
	keyPendingWS      = "pending_workspaces"
	instanceKeyPrefix = "exec_instance:"
	recoveryPrefix    = "run_recovery:"
	metaTTL           = 24 * time.Hour
)

// activateScript 는 Python _ATOMIC_ACTIVATE_SCRIPT 와 같다: 이미 활성이면 0, 동시 실행 한도면 -1, 등록하면 1.
var activateScript = redis.NewScript(`
    local active_key = KEYS[1]
    local max_concurrent = tonumber(ARGV[1])
    local run_id = ARGV[2]
    local ws_id = ARGV[3]
    local owner = ARGV[4]
    if redis.call('HEXISTS', active_key, run_id) == 1 then
        return 0
    end
    if redis.call('HLEN', active_key) >= max_concurrent then
        return -1
    end
    redis.call('HSET', active_key, run_id, ws_id)
    redis.call('HSET', KEYS[2], run_id, owner)
    return 1
    `)

// outcome 은 메시지를 어떻게 끝낼지다.
type outcome int

const (
	outDrop  outcome = iota // ack (끝났거나 버릴 메시지, 또는 맡았다)
	outRetry                // 재시도 큐에 넣고 ack
	outAgain                // 일시 오류: 잠시 뒤 큐에 다시 (nack requeue)
)

type runQueue struct {
	url    string
	log    *slog.Logger
	redis  *redis.Client
	handle func(ctx context.Context, body []byte) outcome

	mu      sync.Mutex
	publish *amqp.Channel
	queue   *amqp.Channel // 메시지 수 조회용 (발행 채널과 같다)

	ctx   context.Context // 새 메시지를 그만 받는다 (Drain)
	stop  context.CancelFunc
	life  context.Context // 연결까지 닫는다 (Close)
	end   context.CancelFunc
	done  chan struct{}
	ready chan struct{} // 처음 연결해 발행할 수 있게 되면 닫힌다
	once  sync.Once
}

func (q *runQueue) start() {
	q.life, q.end = context.WithCancel(context.Background())
	q.ctx, q.stop = context.WithCancel(q.life)
	q.done, q.ready = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(q.done)
		delay := time.Second
		for q.life.Err() == nil {
			if err := q.run(); err != nil && q.life.Err() == nil {
				q.log.Warn(fmt.Sprintf("RabbitMQ 연결이 없다 (%.0f초 뒤 다시): %s", delay.Seconds(), err))
			}
			select {
			case <-q.life.Done():
				return
			case <-time.After(delay):
			}
			delay = min(delay*2, 10*time.Second)
		}
	}()
}

func declare(ch *amqp.Channel) error {
	if err := ch.ExchangeDeclare(runExchange, "direct", true, false, false, false, nil); err != nil {
		return err
	}
	if _, err := ch.QueueDeclare(runQueueName, true, false, false, false, nil); err != nil {
		return err
	}
	if err := ch.QueueBind(runQueueName, "run", runExchange, false, nil); err != nil {
		return err
	}
	_, err := ch.QueueDeclare(runRetryQueue, true, false, false, false, amqp.Table{
		"x-message-ttl": runRetryAfter.Milliseconds(), "x-dead-letter-exchange": runExchange, "x-dead-letter-routing-key": "run",
	})
	return err
}

func (q *runQueue) run() error {
	conn, err := amqp.Dial(q.url)
	if err != nil {
		return err
	}
	defer conn.Close()
	consume, err := conn.Channel()
	if err != nil {
		return err
	}
	if err := consume.Qos(1, 0, false); err != nil {
		return err
	}
	if err := declare(consume); err != nil {
		return err
	}
	pub, err := conn.Channel()
	if err != nil {
		return err
	}
	q.mu.Lock()
	q.publish = pub
	q.mu.Unlock()
	q.once.Do(func() { close(q.ready) })
	defer func() {
		q.mu.Lock()
		q.publish = nil
		q.mu.Unlock()
	}()
	closed := conn.NotifyClose(make(chan *amqp.Error, 1))
	if q.ctx.Err() == nil {
		deliveries, err := consume.ConsumeWithContext(q.ctx, runQueueName, "", false, false, false, false, nil)
		if err != nil {
			return err
		}
		q.log.Info(fmt.Sprintf("RabbitMQ 연결 완료: exchange=%s, queue=%s", runExchange, runQueueName))
		for d := range deliveries {
			q.deliver(d)
		}
	}
	if q.ctx.Err() == nil {
		return errors.New("소비 채널이 닫혔다")
	}
	select {
	case <-q.life.Done():
		return nil
	case err := <-closed:
		return fmt.Errorf("드레인 중 연결이 끊겼다: %v", err)
	}
}

func (q *runQueue) deliver(d amqp.Delivery) {
	switch q.handle(context.WithoutCancel(q.ctx), d.Body) {
	case outRetry:
		// 먼저 재시도 큐에 넣고 ack 한다 (사이에 죽으면 메시지가 둘이 되지만 활성 등록이 한 번만 돌린다)
		if err := q.publishTo(context.WithoutCancel(q.ctx), "", runRetryQueue, d.Body); err != nil {
			q.log.Warn(fmt.Sprintf("재시도 큐에 넣지 못해 다시 넣는다: %s", err))
			time.Sleep(runRetryAfter)
			_ = d.Nack(false, true)
			return
		}
		_ = d.Ack(false)
	case outAgain:
		time.Sleep(runRetryAfter)
		_ = d.Nack(false, true)
	default:
		_ = d.Ack(false)
	}
}

func (q *runQueue) publishTo(ctx context.Context, exchange, key string, body []byte) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.publish == nil {
		return errors.New("RabbitMQ에 연결되지 않았습니다.")
	}
	return q.publish.PublishWithContext(ctx, exchange, key, false, false, amqp.Publishing{
		Body: body, DeliveryMode: amqp.Persistent,
	})
}

// pyISO 는 datetime.now(UTC).isoformat() 이다 (마이크로초가 0 이면 소수점 없이).
func pyISO(t time.Time) string {
	t = t.UTC()
	if t.Nanosecond()/1000 == 0 {
		return t.Format("2006-01-02T15:04:05") + "+00:00"
	}
	return t.Format("2006-01-02T15:04:05.000000") + "+00:00"
}

// enqueue 는 Run 을 큐에 넣고 큐의 메시지 수(대략의 위치)를 준다.
func (q *runQueue) enqueue(ctx context.Context, runID, workspaceID string, priority int) (int, error) {
	if err := q.publishTo(ctx, runExchange, "run", RunMessage(runID, workspaceID, priority, time.Now())); err != nil {
		return 0, err
	}
	position := 0
	q.mu.Lock()
	if q.publish != nil {
		if info, err := q.publish.QueueDeclarePassive(runQueueName, true, false, false, false, nil); err == nil {
			position = info.Messages
		}
	}
	q.mu.Unlock()
	q.log.Info(fmt.Sprintf("Run 큐 등록: run_id=%s, workspace_id=%s, priority=%d, position=%d", runID, workspaceID, priority, position))
	return position, nil
}

// Drain 은 새 메시지를 그만 받는다 (실행 중 Run 은 끝까지 돈다). 발행 연결은 Close 까지 둔다.
func (q *runQueue) Drain() {
	if q.stop != nil {
		q.stop()
	}
}

func (q *runQueue) close() {
	q.Drain()
	if q.end != nil {
		q.end()
		<-q.done
	}
}

// runMeta 는 run_meta:{run} 이다 (Run 을 만든 쪽이 큐에 넣기 전에 쓴다).
type runMeta struct {
	WorkspaceID, Operation, OrganizationID, ProjectID, UserID, PlanRunID string
	TargetResources                                                      []string
}

func metaKey(runID string) string { return "run_meta:" + runID }

// workspace 가 Run 을 큐에 넣을 때 같이 쓴다 (설계 「밖에서 보이는 것」 Run 큐: 같은 run_meta·같은 메시지).
const (
	RunExchange  = runExchange
	RunQueueName = runQueueName
)

type RunMeta = runMeta

func RegisterRunMeta(ctx context.Context, r *redis.Client, runID string, m RunMeta) error {
	return registerRunMeta(ctx, r, runID, m)
}

// RunMessage 는 run_queue 메시지 본문이다 (Python json.dumps — 구분자에 공백, queued_at 은 +00:00).
func RunMessage(runID, workspaceID string, priority int, now time.Time) []byte {
	return []byte(pyjson.Dumps(pyjson.KV("run_id", runID, "workspace_id", workspaceID, "priority", priority, "queued_at", pyISO(now))))
}

func getRunMeta(ctx context.Context, r *redis.Client, runID string) (*runMeta, error) {
	m, err := r.HGetAll(ctx, metaKey(runID)).Result()
	if err != nil || len(m) == 0 {
		return nil, err
	}
	meta := &runMeta{WorkspaceID: m["workspace_id"], Operation: m["operation"], OrganizationID: m["organization_id"],
		ProjectID: m["project_id"], UserID: m["user_id"], PlanRunID: m["plan_run_id"]}
	if raw, ok := m["target_resources"]; ok {
		if v, err := pyjson.Loads([]byte(raw)); err == nil {
			if list, ok := v.([]any); ok {
				for _, item := range list {
					meta.TargetResources = append(meta.TargetResources, pyStr(item))
				}
			}
		}
	}
	return meta, nil
}

// registerRunMeta 는 run_meta 를 쓴다 (24시간). 대상이 있을 때만 target_resources 를 쓴다 (HSET 이라 있던 값은 남는다).
func registerRunMeta(ctx context.Context, r *redis.Client, runID string, m runMeta) error {
	values := []any{"workspace_id", m.WorkspaceID, "operation", m.Operation, "organization_id", m.OrganizationID,
		"project_id", m.ProjectID, "user_id", m.UserID, "plan_run_id", m.PlanRunID}
	if len(m.TargetResources) > 0 {
		list := make([]any, len(m.TargetResources))
		for i, t := range m.TargetResources {
			list[i] = t
		}
		values = append(values, "target_resources", pyjson.Dumps(list))
	}
	if err := r.HSet(ctx, metaKey(runID), values...).Err(); err != nil {
		return err
	}
	return r.Expire(ctx, metaKey(runID), metaTTL).Err()
}

func isCancelled(ctx context.Context, r *redis.Client, runID string) (bool, error) {
	n, err := r.Exists(ctx, "run_cancelled:"+runID).Result()
	return n > 0, err
}
