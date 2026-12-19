package osi.policy

# 스타터 정책: 필수 태그 강제 (plan-policy-enforcement)
#
# 태그를 지원하는(after.tags 가 객체인) 모든 리소스에 대해 required_tags 에 나열한
# 태그 키가 모두 존재하는지 검사한다. 없으면 위반으로 보고한다.
# 조직 표준 태그(Owner/Environment/CostCenter 등)를 강제할 때 사용한다.

import rego.v1

# 필수로 요구할 태그 키 (조직 표준에 맞게 수정)
required_tags := ["Owner", "Environment"]

deny contains msg if {
	rc := input.resource_changes[_]
	rc.change.actions[_] != "delete"

	tags := rc.change.after.tags
	is_object(tags)

	req := required_tags[_]
	not tags[req]

	msg := sprintf("%s: 필수 태그 '%s' 이(가) 없습니다", [rc.address, req])
}
