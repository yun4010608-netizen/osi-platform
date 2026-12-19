package workspace

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
)

// testdata/orgname_vectors.json 은 Python org_rename.validate_org_name 과 repr() 로 만들었다.
func TestOrgNameAndReprMatchPython(t *testing.T) {
	raw, err := os.ReadFile("testdata/orgname_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Names [][3]any
		Reprs [][2]string
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	for _, n := range v.Names {
		got, err := validateOrgName(n[0].(string))
		if n[1].(bool) {
			if err != nil || got != n[2] {
				t.Errorf("validateOrgName(%q) = %q, %v; Python %q", n[0], got, err, n[2])
			}
			continue
		}
		var re *renameError
		if !errors.As(err, &re) || re.status != 422 || re.detail != n[2] {
			t.Errorf("validateOrgName(%q) 오류 = %v; Python %q", n[0], err, n[2])
		}
	}
	for _, r := range v.Reprs {
		if got := pyRepr(r[0]); got != r[1] {
			t.Errorf("pyRepr(%q) = %s; Python %s", r[0], got, r[1])
		}
	}
}
