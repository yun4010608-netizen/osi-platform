package osi.policy

# 스타터 정책: 전체 개방(0.0.0.0/0) 보안 그룹 ingress 차단 (plan-policy-enforcement)
#
# aws_security_group 인라인 ingress 및 aws_security_group_rule(type=ingress) 에서
# cidr_blocks 가 0.0.0.0/0 또는 ::/0 에 열려 있으면 위반으로 보고한다.

import rego.v1

# 전체 개방으로 간주하는 CIDR
open_cidrs := {"0.0.0.0/0", "::/0"}

# aws_security_group 의 인라인 ingress 블록
deny contains msg if {
	rc := input.resource_changes[_]
	rc.change.actions[_] != "delete"
	rc.type == "aws_security_group"

	ingress := rc.change.after.ingress[_]
	cidr := ingress.cidr_blocks[_]
	open_cidrs[cidr]

	msg := sprintf("%s: 보안 그룹 ingress 가 %s 에 열려 있습니다", [rc.address, cidr])
}

# 독립 aws_security_group_rule (type=ingress)
deny contains msg if {
	rc := input.resource_changes[_]
	rc.change.actions[_] != "delete"
	rc.type == "aws_security_group_rule"
	rc.change.after.type == "ingress"

	cidr := rc.change.after.cidr_blocks[_]
	open_cidrs[cidr]

	msg := sprintf("%s: 보안 그룹 규칙이 %s 에 열려 있습니다", [rc.address, cidr])
}
