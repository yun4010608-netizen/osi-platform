package migration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// queue 는 migration-jobs 큐다 (Python MigrationQueue: 기본 exchange, durable, 영속 메시지, prefetch 1, 수동 ack).
// 연결이 끊기면 다시 붙는다. 첫 연결도 RabbitMQ 가 뜰 때까지 1·2·4·8·10초… 간격으로 계속 시도한다 (서비스 시작은 막지 않는다).
// 다른 인스턴스가 실행 중인 작업의 메시지는 버리지 않고 {name}.retry 큐(TTL retryAfter, 지나면 원래 큐로)에 두었다가 다시 본다:
// 그 인스턴스가 죽으면 이 메시지로 넘겨받는다 (claim 의 leaseFor). 큐 앞에 다시 넣으면 뒤 메시지가 밀린다.
type queue struct {
	url, name string
	log       *slog.Logger
	handle    func(ctx context.Context, body []byte) error // 오류면 잠시 뒤 다시 넣는다

	mu      sync.Mutex
	publish *amqp.Channel // 발행용 (소비 채널과 따로)

	ctx      context.Context // 새 메시지 받기를 멈춘다 (Drain). 발행 연결은 남는다
	stop     context.CancelFunc
	life     context.Context // 연결까지 닫는다 (Close)
	end      context.CancelFunc
	done     chan struct{}
	inflight sync.WaitGroup
}

func (q *queue) start() {
	q.life, q.end = context.WithCancel(context.Background())
	q.ctx, q.stop = context.WithCancel(q.life)
	q.done = make(chan struct{})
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

// run 은 한 번 붙어서 연결이 끊길 때까지 소비한다. Drain 뒤에는 소비 없이 발행 연결만 Close 까지 둔다.
func (q *queue) run() error {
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
	if _, err := consume.QueueDeclare(q.name, true, false, false, false, nil); err != nil {
		return err
	}
	if _, err := consume.QueueDeclare(q.name+".retry", true, false, false, false, amqp.Table{
		"x-message-ttl": retryAfter.Milliseconds(), "x-dead-letter-exchange": "", "x-dead-letter-routing-key": q.name,
	}); err != nil {
		return err
	}
	pub, err := conn.Channel()
	if err != nil {
		return err
	}
	q.mu.Lock()
	q.publish = pub
	q.mu.Unlock()
	defer func() {
		q.mu.Lock()
		q.publish = nil
		q.mu.Unlock()
	}()
	closed := conn.NotifyClose(make(chan *amqp.Error, 1))
	if q.ctx.Err() == nil {
		deliveries, err := consume.ConsumeWithContext(q.ctx, q.name, "", false, false, false, false, nil)
		if err != nil {
			return err
		}
		q.log.Info("RabbitMQ 소비자 시작됨: " + q.name)
		for d := range deliveries {
			q.inflight.Add(1)
			q.deliver(d)
			q.inflight.Done()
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

// deliver 는 메시지 하나를 처리한다. 읽을 수 없는 메시지는 버린다 (Python 은 다시 넣어 끝없이 돌았다).
// 처리 중 저장소 오류 같은 일시 오류는 5초 뒤 다시 넣는다 (곧바로 다시 넣으면 같은 메시지가 계속 돈다).
func (q *queue) deliver(d amqp.Delivery) {
	err := q.handle(context.WithoutCancel(q.ctx), d.Body)
	var bad badMessage
	switch {
	case err == nil:
		_ = d.Ack(false)
	case errors.As(err, &bad):
		q.log.Error(fmt.Sprintf("읽을 수 없는 큐 메시지를 버린다: %s", err))
		_ = d.Nack(false, false)
	case errors.Is(err, errBusy):
		// 먼저 retry 큐에 넣고 ack 한다 (사이에 죽으면 메시지가 둘이 되지만 claim 이 한 번만 실행한다)
		if perr := q.publishTo(context.WithoutCancel(q.ctx), q.name+".retry", d.Body); perr != nil {
			q.log.Warn(fmt.Sprintf("retry 큐에 넣지 못해 다시 넣는다: %s", perr))
			time.Sleep(requeueDelay)
			_ = d.Nack(false, true)
			return
		}
		_ = d.Ack(false)
	default:
		q.log.Error(fmt.Sprintf("메시지 처리 실패, 다시 넣는다: %s", err))
		time.Sleep(requeueDelay)
		_ = d.Nack(false, true)
	}
}

var requeueDelay = 5 * time.Second

// retryAfter 는 실행 중인 작업의 메시지를 다시 보기까지의 시간이다.
const retryAfter = 30 * time.Second

// errBusy 는 다른 소비자가 실행 중(갱신이 살아 있음)이라 지금은 잡지 못한 것이다.
var errBusy = errors.New("다른 소비자가 실행 중인 작업")

type badMessage struct{ err error }

func (b badMessage) Error() string { return b.err.Error() }

// send 는 작업을 발행한다. 연결이 없으면 오류다 (Python: RuntimeError → 500).
func (q *queue) send(ctx context.Context, jobID string, req JobCreate) error {
	body, err := json.Marshal(struct {
		JobID string `json:"job_id"`
		JobCreate
	}{jobID, req})
	if err != nil {
		return err
	}
	return q.publishTo(ctx, q.name, body)
}

func (q *queue) publishTo(ctx context.Context, name string, body []byte) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.publish == nil {
		return errors.New("RabbitMQ에 연결되지 않았습니다.")
	}
	return q.publish.PublishWithContext(ctx, "", name, false, false, amqp.Publishing{
		Body: body, DeliveryMode: amqp.Persistent, ContentType: "application/json",
	})
}

// Drain 은 새 메시지를 그만 받는다. 실행 중인 작업은 끝까지 돈다.
func (q *queue) Drain() {
	if q.stop != nil {
		q.stop()
	}
}

// Close 는 소비를 멈추고 실행 중인 작업을 기다린 뒤 연결을 닫는다.
func (q *queue) Close() error {
	q.Drain()
	q.inflight.Wait()
	if q.end != nil {
		q.end()
		<-q.done
	}
	return nil
}
