// 상단 탭 하나에 목록 하나. 목록에 없는 문서는 docusaurus.config.js 의 include 에도 없어야 한다.
const repo = 'https://github.com/yun4010608-netizen/osi-platform'

export default {
  start: [
    { type: 'doc', id: 'start/index', label: 'OSI Platform 소개' },
    { type: 'doc', id: 'start/local', label: '로컬에서 띄우기' },
    { type: 'doc', id: 'deployment-k8s', label: '쿠버네티스에 배포' },
  ],
  guide: [
    { type: 'doc', id: 'environments', label: '로컬과 운영(AWS)' },
    { type: 'doc', id: 'guide/updates', label: '무중단으로 갱신하기' },
    { type: 'doc', id: 'database-migrations', label: 'DB 스키마 마이그레이션' },
    { type: 'doc', id: 'guide/planned', label: '준비 중인 문서' },
  ],
  reference: [
    { type: 'doc', id: 'licenses', label: '의존성 라이선스' },
    { type: 'link', label: 'Helm 차트 값', href: `${repo}/blob/main/deploy/helm/osi-platform/README.md` },
    { type: 'link', label: '예시 정책 (Rego)', href: `${repo}/tree/main/policies` },
    { type: 'link', label: '보안 정책', href: `${repo}/blob/main/SECURITY.md` },
  ],
  design: [
    { type: 'doc', id: 'comparison', label: '다른 OpenTofu 플랫폼과 비교' },
    { type: 'doc', id: 'tool-choices', label: '도구를 고른 근거' },
    { type: 'doc', id: 'state-lock-access', label: 'Run 의 상태·잠금 접근 범위' },
  ],
}
