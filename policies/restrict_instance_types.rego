package osi.policy

# 스타터 정책: EC2 인스턴스 타입 허용 목록 (plan-policy-enforcement)
#
# aws_instance 의 instance_type 이 allowed_instance_types 에 없으면 위반으로
# 보고한다. 비용 통제/표준화에 사용한다. 기본 권고(advisory) 용도로 적합하다.

import rego.v1

# 허용할 인스턴스 타입 (조직 표준에 맞게 수정)
allowed_instance_types := {"t3.micro", "t3.small", "t3.medium", "t3.large"}

deny contains msg if {
	rc := input.resource_changes[_]
	rc.change.actions[_] != "delete"
	rc.type == "aws_instance"

	it := rc.change.after.instance_type
	it != null
	not allowed_instance_types[it]

	msg := sprintf("%s: instance_type '%s' 은 허용 목록에 없습니다", [rc.address, it])
}
