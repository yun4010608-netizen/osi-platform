package logging

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"
)

func TestStructlogKeys(t *testing.T) {
	var buf bytes.Buffer
	log := New(&buf, "launcher", "osi.launcher")
	log.Info("준비 완료", "pid", 7)
	log.Warn("느림")

	lines := bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n"))
	if len(lines) != 2 {
		t.Fatalf("줄 수 = %d, 내용:\n%s", len(lines), buf.String())
	}
	var first, second map[string]any
	if err := json.Unmarshal(lines[0], &first); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(lines[1], &second); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"event": "준비 완료", "level": "info", "service": "launcher", "logger": "osi.launcher", "pid": float64(7)}
	for k, v := range want {
		if first[k] != v {
			t.Errorf("%s = %v, 원함 %v", k, first[k], v)
		}
	}
	if second["level"] != "warning" {
		t.Errorf("경고 level = %v", second["level"])
	}
	// Python 로그와 같은 모양: 2026-10-28T13:12:18.986943Z
	ts, _ := first["timestamp"].(string)
	if _, err := time.Parse("2006-01-02T15:04:05.000000Z", ts); err != nil {
		t.Errorf("timestamp %q: %v", ts, err)
	}
	for _, k := range []string{"msg", "time"} {
		if _, ok := first[k]; ok {
			t.Errorf("slog 기본 키 %q 가 남았다", k)
		}
	}
}
