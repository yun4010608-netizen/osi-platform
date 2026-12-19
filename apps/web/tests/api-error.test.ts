/**
 * API 오류 문구: FastAPI 가 detail 을 문자열 · {message, ...} · 검증 오류 목록으로 보내는 경우
 */
import { describe, it, expect } from 'vitest'
import { getApiErrorDetail, getApiErrorMessage, getApiErrorStatus } from '../src/utils/api-error'

const err = (status: number, data: unknown) => ({ response: { status, data } })

describe('getApiErrorMessage', () => {
  it('uses a string detail', () => {
    expect(getApiErrorMessage(err(422, { detail: '조직 이름은 1~255자여야 합니다.' }), 'x')).toBe('조직 이름은 1~255자여야 합니다.')
  })

  it('uses the message of an object detail (409 {message, workspaces})', () => {
    const e = err(409, { detail: { message: 'Run 이 있어 바꿀 수 없습니다', workspaces: ['a'] } })
    expect(getApiErrorMessage(e, 'x')).toBe('Run 이 있어 바꿀 수 없습니다')
    expect(getApiErrorDetail<{ workspaces: string[] }>(e)?.workspaces).toEqual(['a'])
  })

  it('joins validation error messages', () => {
    const e = err(422, { detail: [{ loc: ['body', 'name'], msg: 'field required' }, { msg: 'too long' }] })
    expect(getApiErrorMessage(e, 'x')).toBe('field required, too long')
  })

  it('falls back when nothing usable is there', () => {
    expect(getApiErrorMessage(new Error('network'), '연결 실패')).toBe('연결 실패')
    expect(getApiErrorMessage(err(500, { detail: {} }), '연결 실패')).toBe('연결 실패')
    expect(getApiErrorStatus(err(404, {}))).toBe(404)
    expect(getApiErrorDetail(err(404, { detail: 'nope' }))).toBeUndefined()
  })
})
