package execution

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// 정답은 testdata 에 고정한 값이다 (옮기기 전 Python 판의 _build_command 결과).
func TestCommandMatchesPython(t *testing.T) {
	var cases struct {
		Commands []struct {
			Name string
			Args struct {
				Operation            string   `json:"operation"`
				WorkspaceName        string   `json:"workspace_name"`
				S3Bucket             string   `json:"s3_bucket"`
				S3Region             string   `json:"s3_region"`
				OrganizationName     string   `json:"organization_name"`
				BackendAssumeRoleARN string   `json:"backend_assume_role_arn"`
				S3EndpointURL        string   `json:"s3_endpoint_url"`
				DynamoDBTable        string   `json:"dynamodb_table"`
				VCSToken             string   `json:"vcs_token"`
				TargetResources      []string `json:"target_resources"`
				UseLockfile          bool     `json:"use_lockfile"`
			}
		}
		Lockfile []string
	}
	data, err := os.ReadFile("testdata/command_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	var golden struct {
		Commands map[string]json.RawMessage
		Lockfile map[string]bool
		StateKey string `json:"state_key"`
	}
	data, _ = os.ReadFile("testdata/command_golden.json")
	if err := json.Unmarshal(data, &golden); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases.Commands {
		a := c.Args
		cmd, err := BuildCommand(CommandOptions{Operation: a.Operation, WorkspaceName: a.WorkspaceName, S3Bucket: a.S3Bucket,
			S3Region: a.S3Region, OrganizationName: a.OrganizationName, BackendAssumeRoleARN: a.BackendAssumeRoleARN,
			S3EndpointURL: a.S3EndpointURL, DynamoDBTable: a.DynamoDBTable, VCSToken: a.VCSToken,
			TargetResources: a.TargetResources, UseLockfile: a.UseLockfile})
		var want struct{ Error string }
		if json.Unmarshal(golden.Commands[c.Name], &want) == nil {
			if err == nil || err.Error() != want.Error {
				t.Errorf("%s: 오류 %v, 원함 %q", c.Name, err, want.Error)
			}
			continue
		}
		var wantCmd []string
		if err := json.Unmarshal(golden.Commands[c.Name], &wantCmd); err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		if !reflect.DeepEqual(cmd, wantCmd) {
			t.Errorf("%s:\n Go     %q\n Python %q", c.Name, cmd, wantCmd)
		}
	}
	for _, v := range cases.Lockfile {
		if got := supportsS3Lockfile(v); got != golden.Lockfile[v] {
			t.Errorf("supports_s3_lockfile(%q) = %v, Python %v", v, got, golden.Lockfile[v])
		}
	}
	if got := RunStateKey("조직 a", "w/s"); got != golden.StateKey {
		t.Errorf("%q", got)
	}
}
