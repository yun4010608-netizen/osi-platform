import { describe, test, expect } from 'vitest'
import { parsePlanJson } from './run-api'
// OpenTofu 1.13.1 로 만든 실제 plan: local_file 둘을 Apply 한 뒤 파일을 밖에서 지우고 다시 Plan (속성은 일부만 남김)
import driftPlan from './__fixtures__/plan-drift.json'

describe('parsePlanJson 드리프트', () => {
  test('resource_drift 를 리소스 변경과 따로 뽑는다', () => {
    const parsed = parsePlanJson(JSON.stringify(driftPlan))!
    expect(parsed.drift.map((r) => [r.address, r.action])).toEqual([
      ['local_file.readme', 'delete'],
      ['local_sensitive_file.token', 'delete'],
    ])
    // 지워진 둘을 다시 만들고, 그대로인 kept 는 변경 목록에 넣지 않는다
    expect(parsed.resources.map((r) => [r.address, r.action])).toEqual([
      ['local_file.readme', 'create'],
      ['local_sensitive_file.token', 'create'],
    ])
    expect([parsed.add, parsed.chg, parsed.des]).toEqual([2, 0, 0])
  })

  test('민감 속성을 표시한다 (드리프트 · 리소스 변경 모두)', () => {
    const parsed = parsePlanJson(JSON.stringify(driftPlan))!
    const sensitive = (list: typeof parsed.drift) =>
      list.find((r) => r.address === 'local_sensitive_file.token')!.attribute_changes!.find((a) => a.attribute === 'content')!.is_sensitive
    expect(sensitive(parsed.drift)).toBe(true)
    expect(sensitive(parsed.resources)).toBe(true)
  })

  test('밖에서 바뀐 속성만 남기고, 안쪽 어딘가가 민감한 값도 가린다', () => {
    const plan = {
      resource_changes: [],
      resource_drift: [
        {
          address: 'aws_s3_bucket.b',
          type: 'aws_s3_bucket',
          name: 'b',
          change: {
            actions: ['update'],
            before: { bucket: 'b', tags: { team: 'a' }, auth: { token: 'x', user: 'u' } },
            after: { bucket: 'b', tags: { team: 'console' }, auth: { token: 'y', user: 'u' } },
            before_sensitive: { auth: { token: true } },
            after_sensitive: { auth: { token: true } },
          },
        },
      ],
    }
    const [r] = parsePlanJson(JSON.stringify(plan))!.drift
    expect(r.attribute_changes!.map((a) => [a.attribute, a.is_sensitive])).toEqual([
      ['tags', false],
      ['auth', true],
    ])
  })
})
