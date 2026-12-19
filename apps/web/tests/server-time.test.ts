import { describe, it, expect } from 'vitest'
import { serverTime } from '@/lib/run-display'

/** 서버는 UTC 시각을 시간대 표시 없이 보낼 때가 있다 ("2026-10-17T15:24:46"). 그냥 읽으면 로컬 시각으로 해석돼 9시간 틀린다. */
describe('serverTime', () => {
  it('시간대 없는 값은 UTC 로 읽는다', () => {
    expect(serverTime('2026-10-17T15:24:46')).toBe(Date.UTC(2026, 9, 17, 15, 24, 46))
  })
  it('Z·오프셋이 있는 값은 그대로', () => {
    expect(serverTime('2026-10-17T15:24:46Z')).toBe(Date.UTC(2026, 9, 17, 15, 24, 46))
    expect(serverTime('2026-10-18T00:24:46+09:00')).toBe(Date.UTC(2026, 9, 17, 15, 24, 46))
  })
})
