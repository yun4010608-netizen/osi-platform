package workspace

import (
	"encoding/json"
	"os"
	"testing"
)

// testdata/webhook_vectors.json 은 Python webhook_service 의 _match_glob·_normalize_repo_url·_should_trigger_for_files 로 만들었다.
func TestWebhookFiltersMatchPython(t *testing.T) {
	raw, err := os.ReadFile("testdata/webhook_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Globs    [][3]any `json:"globs"`
		Repos    [][2]string
		Triggers [][5]any
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	for _, g := range v.Globs {
		if got := matchGlob(g[0].(string), g[1].(string)); got != g[2].(bool) {
			t.Errorf("matchGlob(%q, %q) = %v, Python %v", g[0], g[1], got, g[2])
		}
	}
	for _, r := range v.Repos {
		if got := normalizeRepoURL(r[0]); got != r[1] {
			t.Errorf("normalizeRepoURL(%q) = %q, Python %q", r[0], got, r[1])
		}
	}
	strs := func(v any) []string {
		var out []string
		for _, x := range v.([]any) {
			out = append(out, x.(string))
		}
		return out
	}
	for _, c := range v.Triggers {
		files, known := []string(nil), c[0] != nil
		if known {
			files = strs(c[0])
		}
		if got := shouldTriggerForFiles(files, known, c[1].(bool), strs(c[2]), c[3].(string)); got != c[4].(bool) {
			t.Errorf("shouldTriggerForFiles(%v, %v, %v, %q) = %v, Python %v", c[0], c[1], c[2], c[3], got, c[4])
		}
	}
}

// 서명은 원문 바이트의 HMAC-SHA256 이다 (gateway 와 같은 형식). 기대값은 Python hmac 으로 만들었다.
func TestSignedWith(t *testing.T) {
	raw, sig := []byte(`{"zen":"hi"}`), "sha256=a3fb8cb2d37fc18eec1b036a46a9a8ebd8e210d829b0b02a4be4d03b1d259492"
	if !signedWith("secret", raw, sig) {
		t.Error("맞는 서명을 거부했다")
	}
	if signedWith("other", raw, sig) || signedWith("secret", append(raw, ' '), sig) || signedWith("secret", raw, "") {
		t.Error("틀린 서명을 받았다")
	}
}
