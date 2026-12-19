package execution

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"osi/internal/pyjson"
)

// OpenTofu 실행 명령 (Python execution/services/executor.py _build_command). 명령은 Python 판과 바이트까지 같다
// (Python 이 쓴 정답 파일 testdata/command_golden.json 과 비교한다): 보존된 Plan 컨테이너를 판끼리 이어 쓴다.

// vcsTokenEnv 는 Run 컨테이너가 저장소 토큰(.netrc, 비공개 모듈)을 받는 환경 변수다. 명령에는 토큰을 넣지 않는다.
const vcsTokenEnv = "OSI_VCS_TOKEN"

// retainedApplyCommand 는 승인 뒤 보존된 Plan 컨테이너의 작업 디렉토리에서 그 tfplan 을 적용한다.
var retainedApplyCommand = []string{"sh", "-c", "tofu apply -no-color -input=false tfplan 2>&1"}

// shellQuote 는 셸 작은따옴표 문자열이다 (안의 ' 는 '"'"' 로).
func shellQuote(v string) string { return "'" + strings.ReplaceAll(v, "'", `'"'"'`) + "'" }

// stateTargetsCmd: 전체 삭제 대상. state 의 관리 리소스 주소를 위치 인자("$@")로 모은다 (공백·대괄호가 든 주소도 그대로).
const stateTargetsCmd = `{ tofu state list 2>/dev/null | grep -v '^data\.' > /tmp/osi-targets || true; } && set --` +
	` && while IFS= read -r a; do set -- "$@" "-target=$a"; done < /tmp/osi-targets`

// RunStateKey 는 Run 의 상태 키(S3 backend key)다. 토큰 세션 태그 osi-state-key 와 backend override 가 같은 값을 쓴다.
func RunStateKey(organizationName, workspaceName string) string {
	return "organizations/" + organizationName + "/workspaces/" + workspaceName + "/state.tfstate"
}

// supportsS3Lockfile: OpenTofu 1.10 부터 S3 backend 가 <key>.tflock 으로 잠근다. latest 는 쓰고, 읽을 수 없는 버전은 쓰지 않는다.
func supportsS3Lockfile(version string) bool {
	v := strings.TrimLeft(pyStrip(version), "v")
	if v == "" || v == "latest" {
		return true
	}
	parts := strings.Split(v, ".")
	if len(parts) < 2 {
		return false
	}
	major, err1 := pyInt(parts[0])
	minor, err2 := pyInt(parts[1])
	if err1 != nil || err2 != nil {
		return false
	}
	return major > 1 || (major == 1 && minor >= 10)
}

// pyInt 는 int(s) 다: 앞뒤 공백, 부호, 숫자 사이 밑줄 하나, 유니코드 10진 숫자를 받는다.
func pyInt(s string) (int, error) {
	s = pyStrip(s)
	sign := ""
	if s != "" && (s[0] == '+' || s[0] == '-') {
		sign, s = s[:1], s[1:]
	}
	if s == "" || strings.HasPrefix(s, "_") || strings.HasSuffix(s, "_") || strings.Contains(s, "__") {
		return 0, strconv.ErrSyntax
	}
	digits := strings.ReplaceAll(s, "_", "")
	for _, r := range digits {
		if !unicode.IsDigit(r) {
			return 0, strconv.ErrSyntax
		}
	}
	return strconv.Atoi(sign + pyDecimal(digits))
}

var resourceAddressRE = regexp.MustCompile(`^(module\.[a-zA-Z_][a-zA-Z0-9_-]*\.)*[a-zA-Z_][a-zA-Z0-9_]*\.[a-zA-Z_][a-zA-Z0-9_-]*$`)

// ValidResourceAddress 는 -target 에 넣을 리소스 주소 형식이다 (예: module.vpc.aws_subnet.public).
func ValidResourceAddress(address string) bool { return resourceAddressRE.MatchString(address) }

const stripCloudAwk = `awk '
            /^[[:space:]]*cloud[[:space:]]*\{/ { d=1; next }
            /^[[:space:]]*backend[[:space:]]*"remote"[[:space:]]*\{/ { d=1; next }
            d>0 && /\{/ { d++ }
            d>0 && /\}/ { d--; if(d==0){next} else{next} }
            d==0 { print }
            ' `

const remoteStateAwkBody = ` '
            BEGIN { in_trs=0; in_cfg=0; cfg_d=0; ws_name="" }
            /data.*"terraform_remote_state"/ { in_trs=1 }
            in_trs && /backend[ \t]*=[ \t]*"remote"/ {
                sub(/"remote"/, "\"s3\""); print; next
            }
            in_trs && !in_cfg && /config[ \t]*=[ \t]*\{/ {
                in_cfg=1; cfg_d=1; next
            }
            in_trs && in_cfg {
                if (/\{/) cfg_d++
                if (/\}/) cfg_d--
                if (/name[ \t]*=[ \t]*"[^"]+"/) {
                    n=$0; gsub(/.*name[ \t]*=[ \t]*"/, "", n); gsub(/".*/, "", n)
                    ws_name=n
                }
                if (cfg_d == 0) {
                    in_cfg=0
                    printf "  config = {\n"
                    printf "    bucket = \"%s\"\n", bucket
                    printf "    region = \"%s\"\n", region
                    printf "    key    = \"organizations/%s/workspaces/%s/state.tfstate\"\n", org_name, ws_name
                    if (assume_role_arn != "") {
                        printf "    assume_role = {\n"
                        printf "      role_arn = \"%s\"\n", assume_role_arn
                        printf "      session_name = \"osi-platform-remote-state\"\n"
                        printf "    }\n"
                    }
                    printf "  }\n"
                    ws_name=""
                }
                next
            }
            in_trs && /^\}/ { in_trs=0 }
            { print }
            ' `

const rewriteTFCModuleCmd = `sed -i 's|"app\.terraform\.io/\([^/]*\)/\([^/]*\)/\([^"]*\)"|"git::https://github.com/\1/terraform-\3-\2.git"|g' *.tf 2>/dev/null || true`

// plan 이 성공하면 표시 파일을 남기고 24시간 기다린다: 승인 뒤 apply 가 이 컨테이너에 exec 한다.
const planSleepSuffix = "; PLAN_EXIT=$?; if [ $PLAN_EXIT -eq 0 ]; then touch /tmp/.plan_done && sleep 86400; fi; exit $PLAN_EXIT"

// CommandOptions 는 _build_command 의 인자다.
type CommandOptions struct {
	Operation, WorkspaceName, S3Bucket, S3Region, OrganizationName string
	BackendAssumeRoleARN, S3EndpointURL, DynamoDBTable, VCSToken   string
	TargetResources                                                []string
	UseLockfile                                                    bool
}

// BuildCommand 는 Run 컨테이너의 명령이다: cloud/remote backend 를 S3 로 바꾸고, tofu init, 요청한 작업.
// plan 류는 plan JSON 을 마커 사이에 찍고 성공하면 컨테이너를 살려 둔다. -target 주소가 형식에 맞지 않으면 오류.
func BuildCommand(o CommandOptions) ([]string, error) {
	s3 := pyjson.KV("bucket", o.S3Bucket, "key", RunStateKey(o.OrganizationName, o.WorkspaceName), "region", o.S3Region,
		"encrypt", true, "skip_metadata_api_check", true)
	dynamo := o.DynamoDBTable
	if o.UseLockfile {
		s3 = append(s3, pyjson.Field{Key: "use_lockfile", Value: true})
		dynamo = ""
	}
	if dynamo != "" {
		s3 = append(s3, pyjson.Field{Key: "dynamodb_table", Value: dynamo})
	}
	if o.BackendAssumeRoleARN != "" {
		s3 = append(s3, pyjson.Field{Key: "assume_role", Value: pyjson.KV("role_arn", o.BackendAssumeRoleARN, "session_name", "osi-platform-state-access")})
	}
	if o.S3EndpointURL != "" {
		endpoints := pyjson.KV("s3", o.S3EndpointURL)
		if dynamo != "" {
			endpoints = append(endpoints, pyjson.Field{Key: "dynamodb", Value: o.S3EndpointURL}) // moto·LocalStack 은 같은 주소
		}
		s3 = append(s3, pyjson.KV("endpoints", endpoints, "force_path_style", true, "skip_credentials_validation", true,
			"skip_requesting_account_id", true)...)
	}
	override := pyjson.Dumps(pyjson.KV("terraform", pyjson.KV("backend", pyjson.KV("s3", s3))))

	disableBackend := "for f in *.tf; do " + stripCloudAwk + ` "$f" > "$f.tmp" && mv "$f.tmp" "$f"; done 2>/dev/null || true`
	remoteStateAwk := "awk -v bucket=" + shellQuote(o.S3Bucket) + " -v region=" + shellQuote(o.S3Region) +
		" -v org_name=" + shellQuote(o.OrganizationName) + " -v assume_role_arn=" + shellQuote(o.BackendAssumeRoleARN) + remoteStateAwkBody
	rewriteRemoteState := "grep -rl 'terraform_remote_state' *.tf 2>/dev/null | while read f; do " + remoteStateAwk +
		` "$f" > "$f.tmp" && mv "$f.tmp" "$f"; done 2>/dev/null || true`
	netrc := "true"
	if o.VCSToken != "" {
		netrc = `(umask 077 && printf 'machine github.com login x-access-token password %s\n' "$` + vcsTokenEnv + `" > "$HOME/.netrc")`
	}
	setup := netrc + " && " + disableBackend + " && " + rewriteTFCModuleCmd + " && " + rewriteRemoteState +
		" && echo " + shellQuote(override) + " > override.tf.json"
	const initCmd = "tofu init -no-color -input=false -reconfigure"

	targets := ""
	if len(o.TargetResources) > 0 {
		flags := make([]string, len(o.TargetResources))
		for i, addr := range o.TargetResources {
			if !ValidResourceAddress(addr) {
				return nil, fmt.Errorf("유효하지 않은 리소스 주소: %s", pyReprString(addr))
			}
			flags[i] = "-target=" + addr
		}
		targets = strings.Join(flags, " ")
	}
	withTargets := func(cmd string) string {
		if targets != "" {
			return cmd + " " + targets
		}
		return cmd
	}
	const showJSON = " && echo '___PLAN_JSON_START___' && tofu show -json tfplan && echo '___PLAN_JSON_END___') 2>&1"
	sh := func(script string) []string { return []string{"sh", "-c", script} }

	switch o.Operation {
	case "plan":
		return sh("(" + setup + " && " + initCmd + " && " + withTargets("tofu plan -no-color -input=false -out=tfplan") + showJSON + planSleepSuffix), nil
	case "destroy_plan":
		op := "tofu plan -destroy -no-color -input=false -out=tfplan"
		if targets != "" {
			return sh("(" + setup + " && " + initCmd + " && " + withTargets(op) + showJSON + planSleepSuffix), nil
		}
		// 전체 삭제: state 의 관리 리소스만 -target 으로 (삭제된 리소스를 참조하는 data source 오류를 피한다)
		return sh("(" + setup + " && " + initCmd + " && " + stateTargetsCmd + " && " + op + ` "$@"` + showJSON + planSleepSuffix), nil
	case "apply":
		return sh("(" + setup + " && " + initCmd + " && " + withTargets("tofu apply -auto-approve -no-color -input=false") + ") 2>&1"), nil
	case "destroy":
		op := "tofu destroy -auto-approve -no-color -input=false"
		if targets == "" {
			return sh("(" + setup + " && " + initCmd + " && " + stateTargetsCmd + " && " + op + ` "$@") 2>&1`), nil
		}
		return sh("(" + setup + " && " + initCmd + " && " + withTargets(op) + ") 2>&1"), nil
	}
	return sh("(" + setup + " && " + initCmd + " && tofu " + o.Operation + " -no-color -input=false) 2>&1"), nil
}
