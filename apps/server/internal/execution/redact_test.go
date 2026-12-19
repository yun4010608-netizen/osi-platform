package execution

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// 정답은 testdata 에 고정한 값이다 (옮기기 전 Python 판 redact_plan_output 의 결과).
// Python 이 예외를 내는 입력("error")은 블록 내용을 뺀다.
func TestRedactMatchesPython(t *testing.T) {
	var cases []struct{ Name, Stdout string }
	for _, f := range []string{"testdata/redact_cases.json", "testdata/plan_cases.json"} {
		var part []struct{ Name, Stdout string }
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &part); err != nil {
			t.Fatal(err)
		}
		cases = append(cases, part...)
	}
	var golden map[string]string
	data, _ := os.ReadFile("testdata/redact_golden.json")
	if err := json.Unmarshal(data, &golden); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		want := golden[c.Name]
		if want == "error" {
			start := strings.Index(c.Stdout, planJSONStart) + len(planJSONStart)
			end := strings.Index(c.Stdout[start:], planJSONEnd)
			want = c.Stdout[:start] + "\n" + c.Stdout[start+end:]
		}
		got := RedactPlanOutput(c.Stdout)
		if got != want {
			t.Errorf("%s:\n Go     %q\n Python %q", c.Name, got, want)
		}
		if again := RedactPlanOutput(got); again != got {
			t.Errorf("%s: 두 번째가 다르다", c.Name)
		}
	}
}
