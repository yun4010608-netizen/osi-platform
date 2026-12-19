import { describe, test, expect, vi, beforeEach } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import type { Team } from '@/types'

/**
 * Feature: team-access-enforcement
 * Task 20: 팀 관리 테이블 레이아웃 전환
 *
 * TeamsTab이 카드 그리드 대신 테이블(팀 이름/설명/멤버 수/프로젝트 수/행 작업)로
 * 렌더링되고, 로딩/빈/에러 상태와 "팀 생성" 버튼을 유지하는지 검증.
 *
 * **Validates: Requirements 15.1, 15.3, 15.4**
 */

// useTeams 훅을 모킹하여 각 상태를 제어한다.
const mockUseTeams = vi.fn()
vi.mock('@/hooks/useTeams', () => ({
  useTeams: () => mockUseTeams(),
}))

// 다이얼로그는 이 테스트 범위 밖이므로 가볍게 스텁 처리한다.
vi.mock('./CreateTeamDialog', () => ({
  CreateTeamDialog: () => null,
}))
vi.mock('./TeamDetailDialog', () => ({
  TeamDetailDialog: () => null,
}))

import { TeamsTab } from './TeamsTab'

function makeTeam(overrides: Partial<Team> = {}): Team {
  return {
    id: 't1',
    name: '플랫폼팀',
    description: '플랫폼 인프라 담당',
    members: [
      {
        username: 'alice',
        name: 'Alice',
        email: 'alice@example.com',
        role: 'operator',
        team_role: 'member',
        joined_at: '2024-01-01T00:00:00Z',
      },
    ],
    project_count: 3,
    created_at: '2024-01-01T00:00:00Z',
    updated_at: '2024-01-01T00:00:00Z',
    ...overrides,
  }
}

describe('TeamsTab', () => {
  beforeEach(() => {
    mockUseTeams.mockReset()
  })

  test('팀 목록을 테이블로 렌더링하고 컬럼 헤더와 셀 값을 표시한다', () => {
    mockUseTeams.mockReturnValue({
      teams: [makeTeam()],
      loading: false,
      error: null,
      refetch: vi.fn(),
    })

    render(<TeamsTab />)

    // 시맨틱 테이블 마크업 사용
    const table = screen.getByRole('table')
    expect(table).toBeTruthy()

    // 컬럼 헤더
    const headers = within(table).getAllByRole('columnheader').map(h => h.textContent)
    expect(headers).toContain('팀 이름')
    expect(headers).toContain('설명')
    expect(headers).toContain('멤버 수')
    expect(headers).toContain('프로젝트 수')

    // 행 값: 이름, 멤버 수(members.length=1), 프로젝트 수(3)
    expect(screen.getByText('플랫폼팀')).toBeTruthy()
    expect(screen.getByText('플랫폼 인프라 담당')).toBeTruthy()
    expect(screen.getByText('1')).toBeTruthy()
    expect(screen.getByText('3')).toBeTruthy()

    // 행 작업(상세 보기)은 키보드 접근 가능한 버튼이어야 한다
    expect(screen.getByRole('button', { name: '플랫폼팀 팀 상세 보기' })).toBeTruthy()
  })

  test('조직 관리자에게 "팀 생성" 버튼을 노출한다 (Req 14.1, 15.3)', () => {
    mockUseTeams.mockReturnValue({
      teams: [],
      loading: false,
      error: null,
      refetch: vi.fn(),
    })

    render(<TeamsTab isOrgAdmin />)
    expect(screen.getByRole('button', { name: /팀 생성/ })).toBeTruthy()
  })

  test('팀 관리자(비조직관리자)에게는 "팀 생성" 버튼을 숨기고 스코프된 목록만 보여준다 (Req 14.2)', () => {
    mockUseTeams.mockReturnValue({
      // 서버가 관리 대상 팀만 스코프하여 반환한 상태
      teams: [makeTeam()],
      loading: false,
      error: null,
      refetch: vi.fn(),
    })

    render(<TeamsTab isOrgAdmin={false} />)

    // 생성 액션은 조직 관리자 전용이므로 숨겨진다
    expect(screen.queryByRole('button', { name: /팀 생성/ })).toBeNull()
    // 스코프된 팀 목록(테이블)은 그대로 렌더링된다
    expect(screen.getByRole('table')).toBeTruthy()
    expect(screen.getByText('플랫폼팀')).toBeTruthy()
  })

  test('빈 상태 메시지를 유지한다 (Req 15.4)', () => {
    mockUseTeams.mockReturnValue({
      teams: [],
      loading: false,
      error: null,
      refetch: vi.fn(),
    })

    render(<TeamsTab />)
    expect(screen.getByText('등록된 팀이 없습니다.')).toBeTruthy()
    expect(screen.queryByRole('table')).toBeNull()
  })

  test('에러 상태 메시지를 유지한다 (Req 15.4)', () => {
    mockUseTeams.mockReturnValue({
      teams: [],
      loading: false,
      error: '팀 목록을 불러올 수 없습니다.',
      refetch: vi.fn(),
    })

    render(<TeamsTab />)
    expect(screen.getByText('팀 목록을 불러올 수 없습니다.')).toBeTruthy()
    expect(screen.queryByRole('table')).toBeNull()
  })

  test('로딩 상태에서 스켈레톤 테이블을 표시한다 (Req 15.4)', () => {
    mockUseTeams.mockReturnValue({
      teams: [],
      loading: true,
      error: null,
      refetch: vi.fn(),
    })

    render(<TeamsTab />)
    // 로딩 중에도 테이블 골격(헤더)은 렌더링되고 빈 상태 메시지는 표시하지 않는다
    expect(screen.getByRole('table')).toBeTruthy()
    expect(screen.queryByText('등록된 팀이 없습니다.')).toBeNull()
  })
})
