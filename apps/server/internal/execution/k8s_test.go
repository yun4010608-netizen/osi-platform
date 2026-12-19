package execution

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"

	"k8s.io/apimachinery/pkg/api/resource"
)

// 정답은 testdata 에 고정한 Job·Secret 매니페스트와 stdin 감싸기다 (옮기기 전 Python 판의 결과).
func TestK8sManifestsMatchPython(t *testing.T) {
	var golden struct {
		Manifests map[string]map[string]any
		Wrap      map[string]map[string]any
	}
	data, err := os.ReadFile("testdata/k8s_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &golden); err != nil {
		t.Fatal(err)
	}
	str := func(s string) *string { return &s }
	configs := map[string]ContainerConfig{
		"vcs_token": {Image: "ghcr.io/opentofu/opentofu:1.13.1", Command: []string{"sh", "-c", "tofu plan"}, WorkspacePath: "aws/ops",
			Env: map[string]*string{"AWS_ACCESS_KEY_ID": str("AKIA"), "TF_VAR_x": str("1")}, CPURequest: 1, CPULimit: 1.5,
			MemoryRequestMB: 512, MemoryLimitMB: 4096, TimeoutSeconds: 3600, RunID: "run_ABC_1", WorkspaceID: "ws1",
			VCSRepoURL: "https://github.com/acme/infra.git", VCSBranch: "dev", VCSToken: "ghp_x", IncludeSubmodules: true},
		"no_vcs": {Image: "ghcr.io/opentofu/opentofu:latest", Command: []string{"sh", "-c", "tofu apply"}, WorkspacePath: "/workspace",
			Env: map[string]*string{"OSI_VCS_TOKEN": str("already")}, CPURequest: 1, CPULimit: 2, MemoryRequestMB: 512,
			MemoryLimitMB: 4096, TimeoutSeconds: 7200, RunID: "run-x", VCSBranch: "main", VCSToken: "ghp_y"},
	}
	for name, c := range configs {
		r := &k8sRuntime{namespace: "osi-runs", gitImage: "alpine/git:test"}
		if name == "vcs_token" {
			r.installationID = "inst1"
		}
		job := r.buildJob(c)
		secret := r.buildSecret(c, job.Name)
		for kind, obj := range map[string]any{"job": job, "secret": secret} {
			got, want := normalize(t, obj), normalize(t, golden.Manifests[name][kind])
			if diffs := diffPaths(got, want, kind); len(diffs) > 0 {
				t.Errorf("%s: %v", name, diffs)
			}
		}
	}

	command, stdin, err := wrapStdinEnv([]string{"sh", "-c", "tofu apply tfplan"}, map[string]string{"B": "2", "A_1": "x y", "AWS_SESSION_TOKEN": "t=+/"})
	if err != nil || !reflect.DeepEqual(any(toAny(command)), golden.Wrap["basic"]["command"]) || stdin != golden.Wrap["basic"]["stdin"] {
		t.Errorf("%q %q %v", command, stdin, err)
	}
	for _, c := range []struct {
		name string
		env  map[string]string
	}{{"bad_name", map[string]string{"1A": "x"}}, {"newline", map[string]string{"A": "x\ny"}}} {
		if _, _, err := wrapStdinEnv([]string{"true"}, c.env); err == nil || err.Error() != golden.Wrap[c.name]["error"] {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func toAny(s []string) []any {
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

// normalize 는 두 직렬화를 비교할 모양으로 맞춘다: null·빈 status 를 빼고, 리소스 양은 같은 값이면 같은 글자로.
func normalize(t *testing.T, v any) any {
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var generic any
	json.Unmarshal(data, &generic)
	return clean(generic, "")
}

func clean(v any, key string) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, item := range x {
			if item == nil || (k == "readOnly" && item == false) { // Go 는 기본값(false)을 쓰지 않는다
				continue
			}
			if m, ok := item.(map[string]any); ok && len(m) == 0 && k == "status" {
				continue
			}
			out[k] = clean(item, k)
		}
		if key == "limits" || key == "requests" {
			for k, q := range out {
				if s, ok := q.(string); ok {
					if parsed, err := resource.ParseQuantity(s); err == nil {
						out[k] = parsed.String()
					}
				}
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = clean(item, key)
		}
		return out
	}
	return v
}

// diffPaths 는 두 값이 다른 경로들이다.
func diffPaths(a, b any, path string) []string {
	am, aok := a.(map[string]any)
	bm, bok := b.(map[string]any)
	if aok && bok {
		var out []string
		for k := range am {
			out = append(out, diffPaths(am[k], bm[k], path+"."+k)...)
		}
		for k := range bm {
			if _, ok := am[k]; !ok {
				out = append(out, fmt.Sprintf("%s.%s: Go 에 없음 (Python %v)", path, k, bm[k]))
			}
		}
		return out
	}
	al, aok := a.([]any)
	bl, bok := b.([]any)
	if aok && bok && len(al) == len(bl) {
		var out []string
		for i := range al {
			out = append(out, diffPaths(al[i], bl[i], fmt.Sprintf("%s[%d]", path, i))...)
		}
		return out
	}
	if !reflect.DeepEqual(a, b) {
		return []string{fmt.Sprintf("%s: Go %v, Python %v", path, a, b)}
	}
	return nil
}
