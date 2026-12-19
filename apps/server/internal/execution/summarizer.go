package execution

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"osi/internal/pyjson"
)

// plan AI 요약 (Python execution/services/plan_summarizer.py). 완료된 plan 의 구조화 diff(값 없이 속성 이름과 민감·계산 표시만)를
// Claude Messages API 로 요약한다. Run 완료를 늦추지 않게 뒤에서 돌고, 실패해도 Run 에는 영향이 없다 (상태만 error).

const summaryInflightPrefix = "plan_summary_inflight:" // 생성 중 표시: 없는 pending 은 만들던 인스턴스가 죽은 것이다

var actionPriority = map[string]int{"delete": 0, "replace": 1, "update": 2, "create": 3, "no-op": 9} // 자를 때 위험한 것부터 남긴다

const summarySystemPrompt = "당신은 인프라 코드(OpenTofu/Terraform) 변경을 검토하는 시니어 인프라 엔지니어입니다. " +
	"주어진 plan 변경 요약(민감한 값은 이미 제거되어 있음)을 바탕으로, 리뷰어가 " +
	"승인 전에 알아야 할 내용을 한국어로 간결히 설명하세요. 다음을 포함하세요: " +
	"(1) 무엇이 생성/수정/삭제/교체되는지 핵심 요약, " +
	"(2) 주의가 필요한 위험(삭제·교체·보안 민감 리소스, 데이터 손실 가능성), " +
	"(3) 눈에 띄는 이상 징후. " +
	"입력에 없는 내용은 추측하지 마세요. 값이 (sensitive) 또는 " +
	"(known after apply)로 표시된 항목은 실제 값을 지어내지 말고 그대로 두세요. " +
	"5~8문장 이내로 작성하세요."

// summaryPrompt 는 모델에 보내는 입력이다. 속성 값은 넣지 않는다.
func summaryPrompt(p *PlanSummary, maxResources int) (string, int) {
	var resources []ResourceChange
	for _, r := range p.Resources {
		if r.Action != "no-op" {
			resources = append(resources, r)
		}
	}
	priority := func(a string) int {
		if v, ok := actionPriority[a]; ok {
			return v
		}
		return 5
	}
	sort.SliceStable(resources, func(i, j int) bool { return priority(resources[i].Action) < priority(resources[j].Action) })
	shown := resources[:min(max(0, maxResources), len(resources))]
	lines := make([]string, len(shown))
	for i, r := range shown {
		tokens := make([]string, len(r.AttributeChanges))
		for j, a := range r.AttributeChanges {
			switch {
			case a.Sensitive:
				tokens[j] = a.Attribute + " (sensitive)"
			case a.IsComputed:
				tokens[j] = a.Attribute + " (known after apply)"
			default:
				tokens[j] = a.Attribute
			}
		}
		attrs := "-"
		if len(tokens) > 0 {
			attrs = strings.Join(tokens, ", ")
		}
		lines[i] = fmt.Sprintf("- [%s] %s (attrs: %s)", r.Action, pyStr(r.Address), attrs)
	}
	outputs := "no"
	if p.HasOutputChanges {
		outputs = "yes"
	}
	body := "(no resource changes)"
	if len(lines) > 0 {
		body = strings.Join(lines, "\n")
	}
	prompt := fmt.Sprintf("Plan summary: +%d ~%d -%d, output_changes=%s\nResource changes (%d of %d):\n%s",
		p.Additions, p.Changes, p.Destructions, outputs, len(shown), len(resources), body)
	if len(shown) < len(resources) {
		prompt += fmt.Sprintf("\n(truncated: showing %d of %d resource changes)", len(shown), len(resources))
	}
	return prompt, len(resources)
}

type summarizer struct {
	apiKey, model, baseURL, version string
	timeout                         time.Duration // 요청 하나
	maxResources, maxTokens         int
	http                            *http.Client
	retryBackoff                    time.Duration
	wg                              sync.WaitGroup
	ctx                             context.Context // 끝낼 때 진행 중 요약을 멈춘다 (상태 error)
	cancel                          context.CancelFunc
}

// ask 는 Messages API 를 부른다: 연결 오류·시간 초과·5xx 는 두 번까지, 4xx 는 바로 실패. 키는 오류 메시지에 넣지 않는다.
func (s *summarizer) ask(ctx context.Context, prompt string) (string, error) {
	payload := pyjson.KV("model", s.model, "max_tokens", s.maxTokens, "system", summarySystemPrompt,
		"messages", []any{pyjson.KV("role", "user", "content", prompt)})
	body, err := pyjson.Compact(payload)
	if err != nil {
		return "", err
	}
	for attempt := 1; attempt <= 2; attempt++ {
		reqCtx, cancel := context.WithTimeout(ctx, s.timeout)
		req, _ := http.NewRequestWithContext(reqCtx, "POST", strings.TrimRight(s.baseURL, "/")+"/v1/messages", strings.NewReader(string(body)))
		req.Header.Set("x-api-key", s.apiKey)
		req.Header.Set("anthropic-version", s.version)
		req.Header.Set("content-type", "application/json")
		resp, err := s.http.Do(req)
		var res httpResult
		if err == nil {
			res.Status = resp.StatusCode
			res.Body, err = readAll(resp)
		}
		cancel()
		switch {
		case err != nil:
			if attempt < 2 && ctx.Err() == nil {
				sleep(ctx, s.retryBackoff*time.Duration(attempt))
				continue
			}
			return "", errors.New("Anthropic 연결/타임아웃 실패")
		case res.Status >= 500:
			if attempt < 2 {
				sleep(ctx, s.retryBackoff*time.Duration(attempt))
				continue
			}
			return "", fmt.Errorf("Anthropic 5xx 응답: %d", res.Status)
		case res.Status >= 400:
			return "", fmt.Errorf("Anthropic 4xx 응답: %d", res.Status)
		}
		data, err := jsonObject(res)
		if err != nil {
			return "", err
		}
		content, _ := pyGet(data, "content", []any{})
		items, _ := pyIter(content)
		var text strings.Builder
		for _, item := range items {
			if block, ok := item.(pyjson.Object); ok {
				if kind, _ := pyGet(block, "type", nil); kind == "text" {
					t, _ := pyGet(block, "text", "")
					text.WriteString(pyStr(t))
				}
			}
		}
		if out := pyStrip(text.String()); out != "" {
			return out, nil
		}
		return "", errors.New("빈 요약 응답")
	}
	return "", errors.New("Anthropic 호출 실패")
}

// start 는 워크스페이스 설정(plan_ai_summary_enabled)과 플랫폼 키를 확인하고 요약을 뒤에서 만든다.
func (s *summarizer) start(_ context.Context, c *completion, runID, workspaceID, stdout string) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ctx := s.ctx
		ws, err := c.exec.workspaceConfig(ctx, workspaceID)
		if err != nil {
			c.log.Warn(fmt.Sprintf("plan_ai_summary_enabled 조회 실패 (요약 스킵): run_id=%s, error=%v", runID, err))
			return
		}
		if enabled, _ := pyGet(ws, "plan_ai_summary_enabled", false); !pyTruthy(enabled) {
			return // 워크스페이스 미활성 → 상태 none
		}
		set := func(status string, fields ...field) {
			if err := c.store.updateFields(context.WithoutCancel(ctx), runID, append([]field{{"plan_ai_summary_status", status}}, fields...)...); err != nil {
				c.log.Warn(fmt.Sprintf("plan AI 요약 상태 저장 실패 (무시): run_id=%s", runID))
			}
		}
		if s.apiKey == "" {
			set("disabled")
			return
		}
		var plan *PlanSummary
		if _, body := ExtractPlanJSON(stdout); body != nil && *body != "" {
			plan, _ = ParsePlanJSON(*body) // 읽지 못하면 건너뛴다
		}
		if plan == nil || (len(plan.Resources) == 0 && !plan.HasOutputChanges) {
			set("skipped")
			c.log.Info(fmt.Sprintf("plan AI 요약 스킵(변경 없음/파싱 불가): run_id=%s", runID))
			return
		}
		started := time.Now()
		prompt, total := summaryPrompt(plan, s.maxResources)
		overall := 3*s.timeout + 10*time.Second
		// pending 보다 먼저 진행 중 표시를 올린다 (반대 순서면 정리 작업이 그 사이 pending 을 고아로 본다)
		c.redis.Set(ctx, summaryInflightPrefix+runID, "1", overall+60*time.Second)
		set("pending")
		askCtx, cancel := context.WithTimeout(ctx, overall)
		text, err := s.ask(askCtx, prompt)
		cancel()
		if err != nil {
			set("error")
			c.log.Warn(fmt.Sprintf("plan AI 요약 생성 실패 (무시): run_id=%s, error=%v", runID, err))
			return
		}
		set("ok", field{"plan_ai_summary", text}, field{"plan_ai_summary_model", s.model}, field{"plan_ai_summary_generated_at", utcnow()})
		c.log.Info(fmt.Sprintf("plan AI 요약 생성 완료: run_id=%s, model=%s, resources=%d, %.2fs", runID, s.model, total, time.Since(started).Seconds()))
	}()
}

// stop 은 진행 중 요약을 멈추고(상태 error) 끝나기를 기다린다.
func (s *summarizer) stop() {
	s.cancel()
	s.wg.Wait()
}

func readAll(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}

// newSummarizer 는 plan AI 요약기다. EXEC_PLAN_AI_SUMMARY_ENABLED 가 거짓이면 nil (전역 끄기).
func newSummarizer(getenv func(string) string) (*summarizer, error) {
	enabled, err := parseBool(getenv("EXEC_PLAN_AI_SUMMARY_ENABLED"), true)
	if err != nil {
		return nil, fmt.Errorf("EXEC_PLAN_AI_SUMMARY_ENABLED: %w", err)
	}
	if !enabled {
		return nil, nil
	}
	timeout, err := strconv.ParseFloat(or(getenv("EXEC_PLAN_AI_SUMMARY_TIMEOUT"), "30"), 64)
	if err != nil {
		return nil, fmt.Errorf("EXEC_PLAN_AI_SUMMARY_TIMEOUT: %w", err)
	}
	maxResources, err := envInt(getenv, "EXEC_PLAN_AI_SUMMARY_MAX_RESOURCES", 200)
	if err != nil {
		return nil, err
	}
	maxTokens, err := envInt(getenv, "EXEC_PLAN_AI_SUMMARY_MAX_TOKENS", 1024)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &summarizer{apiKey: getenv("EXEC_ANTHROPIC_API_KEY"), model: or(getenv("EXEC_ANTHROPIC_MODEL"), "claude-haiku-5-5"),
		baseURL: or(getenv("EXEC_ANTHROPIC_BASE_URL"), "https://api.anthropic.com"), version: or(getenv("EXEC_ANTHROPIC_VERSION"), "2023-06-01"),
		timeout: time.Duration(timeout * float64(time.Second)), maxResources: maxResources, maxTokens: maxTokens,
		http: &http.Client{}, retryBackoff: 500 * time.Millisecond, ctx: ctx, cancel: cancel}, nil
}
