package osi.policy

# 스타터 정책: 공개(public) S3 ACL 차단 (plan-policy-enforcement)
#
# after.acl 값이 공개 ACL(public-read 등)인 리소스를 위반으로 보고한다.
# aws_s3_bucket_acl 및 레거시 aws_s3_bucket.acl 을 함께 커버한다.

import rego.v1

# 공개로 간주하는 ACL 값
public_acls := {"public-read", "public-read-write", "authenticated-read"}

deny contains msg if {
	rc := input.resource_changes[_]
	rc.change.actions[_] != "delete"

	acl := rc.change.after.acl
	public_acls[acl]

	msg := sprintf("%s: 공개 ACL '%s' 은 허용되지 않습니다", [rc.address, acl])
}
