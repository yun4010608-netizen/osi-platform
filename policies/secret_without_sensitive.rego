package osi.policy

# 스타터 정책: sensitive 표시 없는 평문 시크릿 감지 (plan-policy-enforcement, v1)
#
# `tofu show -json` (plan JSON)을 input 으로 받아, 리소스의 after 값 전체를 재귀적으로
# 순회하며(top-level 뿐 아니라 tags/triggers/환경변수 등 중첩 포함) 속성 이름이 시크릿
# 패턴(password/secret/token/...)이면서 평문 문자열이고, 해당 경로가 sensitive 로
# 표시되지 않은 경우를 위반으로 보고한다.
#
# 프로바이더가 sensitive 로 표시한 필드(예: aws_db_instance.password)는 after_sensitive
# 에 표시되므로 자동으로 제외된다 — 즉 "sensitive 처리를 빠뜨린 평문 시크릿"만 잡는다.
#
# `import rego.v1` 로 작성하여 OPA 0.59+ 및 1.x 양쪽에서 동일하게 동작한다.

import rego.v1

# 시크릿으로 간주할 속성 이름 패턴 (소문자 부분일치)
secret_key_patterns := [
	"password",
	"secret",
	"token",
	"private_key",
	"access_key",
	"api_key",
]

is_secret_key(k) if {
	is_string(k)
	some i
	contains(lower(k), secret_key_patterns[i])
}

# after_sensitive 구조에서 값이 true 인 모든 경로 집합
sensitive_paths(sens) := {path |
	walk(sens, [path, v])
	v == true
}

# path 가 sensitive 로 표시된 경로이거나 그 하위 경로인지
is_sensitive(sens, path) if {
	sp := sensitive_paths(sens)[_]
	count(sp) <= count(path)
	array.slice(path, 0, count(sp)) == sp
}

deny contains msg if {
	rc := input.resource_changes[_]
	rc.change.actions[_] != "delete"

	# after 값 전체를 재귀 순회하여 평문 문자열 leaf 를 찾는다
	walk(rc.change.after, [path, value])
	is_string(value)
	value != ""

	# leaf 의 속성 이름(경로 마지막 요소)이 시크릿 패턴에 해당
	key := path[count(path) - 1]
	is_secret_key(key)

	# 해당 경로가 sensitive 로 표시되지 않았을 때만 위반
	not is_sensitive(object.get(rc.change, "after_sensitive", {}), path)

	msg := sprintf(
		"%s: 속성 '%s' 이(가) sensitive 표시 없이 평문으로 설정되었습니다. 변수의 sensitive 처리 또는 secret 매니저 참조를 사용하세요.",
		[rc.address, sprintf("%v", [key])],
	)
}
