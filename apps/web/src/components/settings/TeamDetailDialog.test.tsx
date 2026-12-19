import { describe, test, expect, vi, beforeEach } from 'vitest'
import { Children, isValidElement, type ReactNode } from 'react'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import type { Project, Team } from '@/types'

/**
 * Feature: team-access-enforcement
 * Task 22 (+ 팀→프로젝트 게이트 관리): 팀 상세 — team_role 관리, 권한 게이팅,
 * 그리고 팀에 프로젝트(팀 게이트) 추가/제거.
 *
 * - 관리 권한(canManage)이 있을 때 멤버의 team_role 토글이 올바른 엔드포인트
 *   (teamApi.setMemberRole)를 호출하고 상세를 재조회(refetch)한다.
 * - canManage일 때 프로젝트 추가가 projectApi.assignTeam(팀 게이트)을 호출하고
 *   목록을 재조회한다. 할당된 프로젝트는 제거할 수 있다.
 * - 비권한 사용자에게는 변경 컨트롤을 숨긴다.
 * - 기존 멤버 추가/제거 동작을 보존한다.
 *
 * **Validates: Requirements 15.2, 13.2, 13.3**
 */

// team-api를 모킹하여 호출을 검증한다.
const setMemberRole = vi.fn()
const addMember = vi.fn()
const removeMember = vi.fn()
const getTeam = vi.fn()
const deleteTeam = vi.fn()

vi.mock('@/services/team-api', () => ({
  teamApi: {
    get: (...a: unknown[]) => getTeam(...a),
    addMember: (...a: unknown[]) => addMember(...a),
    removeMember: (...a: unknown[]) => removeMember(...a),
    setMemberRole: (...a: unknown[]) => setMemberRole(...a),
    delete: (...a: unknown[]) => deleteTeam(...a),
  },
}))

// project-api를 모킹하여 팀 게이트 부여/회수 및 프로젝트 목록 조회를 검증한다.
const listProjects = vi.fn()
const listProjectTeams = vi.fn()
const assignTeam = vi.fn()
const removeTeam = vi.fn()
const listUserAccess = vi.fn()
const grantUserAccess = vi.fn()
const updateUserAccess = vi.fn()
const revokeUserAccess = vi.fn()

vi.mock('@/services/project-api', () => ({
  projectApi: {
    list: (...a: unknown[]) => listProjects(...a),
    listTeams: (...a: unknown[]) => listProjectTeams(...a),
    assignTeam: (...a: unknown[]) => assignTeam(...a),
    removeTeam: (...a: unknown[]) => removeTeam(...a),
    listUserAccess: (...a: unknown[]) => listUserAccess(...a),
    grantUserAccess: (...a: unknown[]) => grantUserAccess(...a),
    updateUserAccess: (...a: unknown[]) => updateUserAccess(...a),
    revokeUserAccess: (...a: unknown[]) => revokeUserAccess(...a),
  },
}))

// radix Select은 jsdom에서 포인터 이벤트 이슈가 있으므로, 값 변경을 결정적으로
// 구동하기 위해 네이티브 select로 대체한다. 트리거의 aria-label을 네이티브
// select로 전달하여 복수 combobox를 이름으로 구분할 수 있게 한다.
interface MockSelectProps {
  value?: string
  onValueChange?: (value: string) => void
  disabled?: boolean
  children?: ReactNode
  'aria-label'?: string
}

// Tabs는 jsdom에서 활성 탭만 렌더하므로, 상호작용 테스트를 결정적으로 만들기
// 위해 모든 TabsContent를 항상 렌더하는 단순 목으로 대체한다.
vi.mock('@/components/ui/tabs', () => ({
  Tabs: ({ children }: { children?: ReactNode }) => <div>{children}</div>,
  TabsList: ({ children }: { children?: ReactNode }) => <div>{children}</div>,
  TabsTrigger: ({ children }: { children?: ReactNode }) => <button>{children}</button>,
  TabsContent: ({ children }: { children?: ReactNode }) => <div>{children}</div>,
}))

vi.mock('@/components/ui/select', () => ({
  Select: ({ value, onValueChange, disabled, children }: MockSelectProps) => {
    let label: string | undefined
    Children.forEach(children, child => {
      if (isValidElement(child)) {
        const childLabel = (child.props as { 'aria-label'?: string })['aria-label']
        if (childLabel) label = childLabel
      }
    })
    return (
      <select
        role="combobox"
        aria-label={label}
        value={value}
        disabled={disabled}
        onChange={e => onValueChange?.(e.target.value)}
      >
        {children}
      </select>
    )
  },
  SelectTrigger: ({ children }: MockSelectProps) => <>{children}</>,
  SelectValue: () => null,
  SelectContent: ({ children }: MockSelectProps) => <>{children}</>,
  SelectItem: ({ value, children }: MockSelectProps) => <option value={value}>{children}</option>,
}))

import { TeamDetailDialog } from './TeamDetailDialog'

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
    project_count: 1,
    created_at: '2024-01-01T00:00:00Z',
    updated_at: '2024-01-01T00:00:00Z',
    ...overrides,
  }
}

function makeProject(overrides: Partial<Project> = {}): Project {
  return {
    id: 'p1',
    organization_id: 'org1',
    name: 'infra',
    default_role_arn: null,
    workspace_count: 0,
    team_count: 0,
    created_at: '2024-01-01T00:00:00Z',
    updated_at: '2024-01-01T00:00:00Z',
    ...overrides,
  }
}

describe('TeamDetailDialog', () => {
  beforeEach(() => {
    setMemberRole.mockReset().mockResolvedValue({ data: {} })
    addMember.mockReset().mockResolvedValue({ data: {} })
    removeMember.mockReset().mockResolvedValue({ data: {} })
    deleteTeam.mockReset().mockResolvedValue({ data: {} })
    getTeam.mockReset().mockResolvedValue({ data: makeTeam() })

    // 프로젝트 목록: infra(p1, 이 팀에 할당됨), backend(p2, 미할당)
    listProjects.mockReset().mockResolvedValue({
      data: {
        items: [makeProject({ id: 'p1', name: 'infra' }), makeProject({ id: 'p2', name: 'backend' })],
        total: 2,
      },
    })
    listProjectTeams.mockReset().mockImplementation((projectId: string) =>
      Promise.resolve({
        data: {
          items:
            projectId === 'p1'
              ? [
                  {
                    id: 'a1',
                    project_id: 'p1',
                    team_id: 't1',
                    access_level: 'read',
                    created_at: '',
                    updated_at: '',
                  },
                ]
              : [],
          total: projectId === 'p1' ? 1 : 0,
        },
      }),
    )
    assignTeam.mockReset().mockResolvedValue({ data: {} })
    removeTeam.mockReset().mockResolvedValue({ data: {} })
    listUserAccess.mockReset().mockResolvedValue({ data: { items: [], total: 0 } })
    grantUserAccess.mockReset().mockResolvedValue({ data: {} })
    updateUserAccess.mockReset().mockResolvedValue({ data: {} })
    revokeUserAccess.mockReset().mockResolvedValue({ data: {} })
  })

  test('canManage일 때 team_role 토글이 setMemberRole을 올바른 인자로 호출하고 재조회한다 (Req 13.2)', async () => {
    render(
      <TeamDetailDialog open teamId="t1" onClose={() => {}} onUpdated={() => {}} canManage />,
    )

    await waitFor(() => expect(getTeam).toHaveBeenCalledTimes(1))
    const select = await screen.findByRole('combobox', { name: 'alice 팀 역할' })

    fireEvent.change(select, { target: { value: 'admin' } })

    await waitFor(() =>
      expect(setMemberRole).toHaveBeenCalledWith('t1', 'alice', 'admin'),
    )
    await waitFor(() => expect(getTeam).toHaveBeenCalledTimes(2))
  })

  test('비권한 사용자(canManage=false)에게는 team_role 변경 컨트롤을 숨긴다 (Req 13.2)', async () => {
    render(
      <TeamDetailDialog open teamId="t1" onClose={() => {}} onUpdated={() => {}} />,
    )

    await waitFor(() => expect(getTeam).toHaveBeenCalledTimes(1))
    expect(await screen.findByText('Alice')).toBeTruthy()
    expect(screen.queryByRole('combobox', { name: 'alice 팀 역할' })).toBeNull()
    expect(setMemberRole).not.toHaveBeenCalled()
  })

  test('기존 멤버 추가 동작을 보존한다', async () => {
    render(
      <TeamDetailDialog open teamId="t1" onClose={() => {}} onUpdated={() => {}} canManage />,
    )
    await waitFor(() => expect(getTeam).toHaveBeenCalledTimes(1))

    const input = screen.getByPlaceholderText('사용자명 입력')
    fireEvent.change(input, { target: { value: 'bob' } })
    fireEvent.click(screen.getByRole('button', { name: '멤버 추가' }))

    await waitFor(() => expect(addMember).toHaveBeenCalledWith('t1', 'bob'))
    await waitFor(() => expect(getTeam).toHaveBeenCalledTimes(2))
  })

  test('기존 멤버 제거 동작을 보존한다', async () => {
    render(
      <TeamDetailDialog open teamId="t1" onClose={() => {}} onUpdated={() => {}} canManage />,
    )
    await waitFor(() => expect(getTeam).toHaveBeenCalledTimes(1))

    fireEvent.click(await screen.findByRole('button', { name: 'alice 멤버 제거' }))

    await waitFor(() => expect(removeMember).toHaveBeenCalledWith('t1', 'alice'))
    await waitFor(() => expect(getTeam).toHaveBeenCalledTimes(2))
  })

  test('canManage일 때 프로젝트 추가가 assignTeam(팀 게이트)을 호출하고 재조회한다 (Req 13.3)', async () => {
    const onUpdated = vi.fn()
    render(
      <TeamDetailDialog open teamId="t1" onClose={() => {}} onUpdated={onUpdated} canManage />,
    )

    // 프로젝트 로드 완료 대기 (할당된 infra가 목록에 표시됨)
    expect(await screen.findByText('infra')).toBeTruthy()

    const projectSelect = screen.getByRole('combobox', { name: '추가할 프로젝트 선택' })
    fireEvent.change(projectSelect, { target: { value: 'p2' } })
    fireEvent.click(screen.getByRole('button', { name: '프로젝트 추가' }))

    await waitFor(() => expect(assignTeam).toHaveBeenCalledWith('p2', 't1', 'read'))
    // 재조회 및 부모 갱신
    await waitFor(() => expect(listProjects).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(onUpdated).toHaveBeenCalled())
  })

  test('canManage일 때 할당된 프로젝트를 removeTeam으로 제거한다 (Req 13.3)', async () => {
    render(
      <TeamDetailDialog open teamId="t1" onClose={() => {}} onUpdated={() => {}} canManage />,
    )

    fireEvent.click(await screen.findByRole('button', { name: 'infra 프로젝트 게이트 제거' }))

    await waitFor(() => expect(removeTeam).toHaveBeenCalledWith('p1', 't1'))
    await waitFor(() => expect(listProjects).toHaveBeenCalledTimes(2))
  })

  test('per-user 권한: 프로젝트 선택 후 멤버 레벨 변경이 grantUserAccess를 호출한다 (Req 16.2)', async () => {
    render(
      <TeamDetailDialog open teamId="t1" onClose={() => {}} onUpdated={() => {}} canManage />,
    )

    // 게이트 프로젝트(infra=p1) 로드 대기
    expect(await screen.findByText('infra')).toBeTruthy()

    // per-user 관리 대상 프로젝트 선택
    const permProjectSelect = screen.getByRole('combobox', {
      name: '권한 관리할 프로젝트 선택',
    })
    fireEvent.change(permProjectSelect, { target: { value: 'p1' } })

    // 선택 후 user-access 목록을 조회한다
    await waitFor(() => expect(listUserAccess).toHaveBeenCalledWith('p1'))

    // alice의 권한 레벨을 write로 변경 → 기존 기록 없으므로 grant(POST)
    const levelSelect = await screen.findByRole('combobox', { name: 'alice 권한 레벨' })
    fireEvent.change(levelSelect, { target: { value: 'write' } })

    await waitFor(() =>
      expect(grantUserAccess).toHaveBeenCalledWith('p1', 'alice', 'write'),
    )
  })

  test('per-user 권한: 기존 기록이 있으면 updateUserAccess(PATCH)를 호출한다', async () => {
    listUserAccess.mockResolvedValue({
      data: {
        items: [
          {
            id: 'ua1',
            project_id: 'p1',
            username: 'alice',
            permission_level: 'plan',
            created_at: '',
            updated_at: '',
          },
        ],
        total: 1,
      },
    })
    render(
      <TeamDetailDialog open teamId="t1" onClose={() => {}} onUpdated={() => {}} canManage />,
    )
    expect(await screen.findByText('infra')).toBeTruthy()
    fireEvent.change(
      screen.getByRole('combobox', { name: '권한 관리할 프로젝트 선택' }),
      { target: { value: 'p1' } },
    )
    await waitFor(() => expect(listUserAccess).toHaveBeenCalledWith('p1'))

    const levelSelect = await screen.findByRole('combobox', { name: 'alice 권한 레벨' })
    fireEvent.change(levelSelect, { target: { value: 'admin' } })

    await waitFor(() =>
      expect(updateUserAccess).toHaveBeenCalledWith('p1', 'alice', 'admin'),
    )
  })

  test('canManage=false면 프로젝트 추가/제거 컨트롤을 숨긴다', async () => {
    render(
      <TeamDetailDialog open teamId="t1" onClose={() => {}} onUpdated={() => {}} />,
    )

    // 할당된 프로젝트 이름은 표시되지만 컨트롤은 없어야 한다
    expect((await screen.findAllByText('infra')).length).toBeGreaterThan(0)
    expect(screen.queryByRole('button', { name: '프로젝트 추가' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'infra 프로젝트 게이트 제거' })).toBeNull()
    expect(screen.queryByRole('combobox', { name: '추가할 프로젝트 선택' })).toBeNull()
  })
})
