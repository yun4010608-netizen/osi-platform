package osi.policy

# 스타터 정책: RDS 저장 암호화 강제 (plan-policy-enforcement)
#
# aws_db_instance 의 storage_encrypted 가 명시적으로 true 가 아니면 위반으로
# 보고한다. (값이 known-after-apply 인 경우에도 위반으로 볼 수 있으므로, 필요 시
# 조직 상황에 맞게 조정한다.)

import rego.v1

is_encrypted(rc) if {
	rc.change.after.storage_encrypted == true
}

deny contains msg if {
	rc := input.resource_changes[_]
	rc.change.actions[_] != "delete"
	rc.type == "aws_db_instance"

	not is_encrypted(rc)

	msg := sprintf("%s: RDS storage_encrypted 가 활성화되어야 합니다", [rc.address])
}
