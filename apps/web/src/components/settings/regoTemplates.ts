import type { PolicyEnforcementLevel } from '@/types'

/**
 * 기본 정책 템플릿 (plan-policy-enforcement).
 *
 * OpenTofu/Terraform plan(`tofu show -json`)에서 널리 쓰이는 규칙들을 Rego 템플릿으로
 * 제공한다. 정책 생성 시 편집기에 넣어 시작점으로 사용한다(선택 즉시 활성화되지 않음 —
 * 저장 후 프로젝트에 부착하거나 조직 전역 범위로 지정해야 적용됨).
 *
 * 모든 템플릿은 `package osi.policy` + `import rego.v1` 규약을 따르며, opa 로 검증됨.
 * 엔진 레포의 `policies/*.rego` 와 동일 내용이다.
 */
export interface RegoTemplate {
  id: string
  name: string
  description: string
  enforcement_level: PolicyEnforcementLevel
  rego: string
}

const SECRET_WITHOUT_SENSITIVE = `package osi.policy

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
  some i
  contains(lower(k), secret_key_patterns[i])
}

is_marked_sensitive(rc, key) if {
  rc.change.after_sensitive[key] == true
}

deny contains msg if {
  rc := input.resource_changes[_]
  rc.change.actions[_] != "delete"

  val := rc.change.after[key]
  is_secret_key(key)
  val != null
  is_string(val)
  not is_marked_sensitive(rc, key)

  msg := sprintf("%s: 속성 '%s' 이(가) sensitive 표시 없이 평문으로 설정되었습니다.", [rc.address, key])
}
`

const REQUIRED_TAGS = `package osi.policy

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
`

const S3_NO_PUBLIC_ACL = `package osi.policy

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
`

const NO_PUBLIC_INGRESS = `package osi.policy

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
`

const RDS_ENCRYPTION = `package osi.policy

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
`

const RESTRICT_INSTANCE_TYPES = `package osi.policy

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
`

export const REGO_TEMPLATES: RegoTemplate[] = [
  {
    id: 'secret_without_sensitive',
    name: '민감값 평문 노출 차단',
    description: 'sensitive 표시 없이 평문으로 설정된 secret/password/token 속성을 차단합니다.',
    enforcement_level: 'mandatory',
    rego: SECRET_WITHOUT_SENSITIVE,
  },
  {
    id: 'required_tags',
    name: '필수 태그 강제',
    description: '태그 지원 리소스에 Owner/Environment 등 필수 태그가 있는지 검사합니다.',
    enforcement_level: 'mandatory',
    rego: REQUIRED_TAGS,
  },
  {
    id: 's3_no_public_acl',
    name: '공개 S3 ACL 차단',
    description: 'public-read 등 공개 ACL로 설정된 S3 버킷/ACL을 차단합니다.',
    enforcement_level: 'mandatory',
    rego: S3_NO_PUBLIC_ACL,
  },
  {
    id: 'no_public_ingress',
    name: '전체 개방 보안그룹 차단',
    description: '0.0.0.0/0(::/0)로 열린 보안 그룹 ingress를 차단합니다.',
    enforcement_level: 'mandatory',
    rego: NO_PUBLIC_INGRESS,
  },
  {
    id: 'rds_encryption',
    name: 'RDS 저장 암호화 강제',
    description: 'aws_db_instance의 storage_encrypted가 true인지 검사합니다.',
    enforcement_level: 'mandatory',
    rego: RDS_ENCRYPTION,
  },
  {
    id: 'restrict_instance_types',
    name: 'EC2 인스턴스 타입 제한',
    description: '허용 목록에 없는 EC2 instance_type을 경고합니다(비용/표준화).',
    enforcement_level: 'advisory',
    rego: RESTRICT_INSTANCE_TYPES,
  },
]
