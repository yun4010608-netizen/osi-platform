/**
 * Property 11: 워크스페이스 전체 선택 토글
 * Property 12: 워크스페이스 선택 시 다음 버튼 활성화
 *
 * **Validates: Requirements 8.2, 8.4, 8.5, 8.6, 8.7**
 *
 * Property 11: For any workspace list, checking "전체 선택" checks all individual checkboxes,
 * and unchecking it unchecks all.
 *
 * Property 12: For any workspace selection combination, the "다음" button is enabled when
 * at least 1 workspace is selected and disabled when 0 are selected.
 */
import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, screen, fireEvent, cleanup, act } from '@testing-library/react'
import * as fc from 'fast-check'
import { WorkspaceSelectStep } from '../src/components/migration/WorkspaceSelectStep'
import type { TFCWorkspace } from '../src/types/migration'

/* ── mock migration API (prevent actual fetch) ───────── */
vi.mock('@/services/migration-api', () => ({
  migrationApi: {
    listWorkspaces: vi.fn().mockResolvedValue({ data: { workspaces: [], pagination: null } }),
  },
}))

afterEach(() => {
  cleanup()
})

const nameArb = fc.tuple(
  fc.constantFrom(...'abcdefghijklmnopqrstuvwxyz'.split('')),
  fc.stringOf(fc.constantFrom(...'abcdefghijklmnopqrstuvwxyz0123456789_-'.split('')), { minLength: 0, maxLength: 14 }),
).map(([first, rest]) => first + rest)

const tfVersionArb = fc.tuple(fc.integer({ min: 0, max: 9 }), fc.integer({ min: 0, max: 9 }))
  .map(([minor, patch]) => `1.${minor}.${patch}`)

const workspaceArb = fc.record({
  id: fc.uuid(),
  name: nameArb,
  terraform_version: tfVersionArb,
  updated_at: fc.constant('2024-01-15T10:00:00Z'),
})

const workspaceListArb = fc.array(workspaceArb, { minLength: 1, maxLength: 8 })
  .map(wss => {
    const seenId = new Set<string>()
    const seenName = new Set<string>()
    return wss.filter(w => {
      if (seenId.has(w.id) || seenName.has(w.name)) return false
      seenId.add(w.id)
      seenName.add(w.name)
      return true
    })
  })
  .filter(wss => wss.length > 0)

function renderWithWorkspaces(
  workspaces: TFCWorkspace[],
  selectedIds: string[],
  overrides: { onToggle?: typeof vi.fn; onToggleAll?: typeof vi.fn } = {},
) {
  const onToggle = overrides.onToggle ?? vi.fn()
  const onToggleAll = overrides.onToggleAll ?? vi.fn()
  const onNext = vi.fn()
  const onWorkspacesLoaded = vi.fn()

  render(
    <WorkspaceSelectStep
      projectId="proj-1"
      workspaces={workspaces}
      selectedIds={selectedIds}
      onWorkspacesLoaded={onWorkspacesLoaded}
      onToggle={onToggle}
      onToggleAll={onToggleAll}
      onNext={onNext}
    />
  )

  return { onToggle, onToggleAll, onNext }
}

describe('Property 11: 워크스페이스 전체 선택 토글', () => {
  it('select-all checkbox triggers toggleAll for any workspace list', { timeout: 30_000 }, async () => {
    await fc.assert(
      fc.asyncProperty(workspaceListArb, async (workspaces) => {
        cleanup()

        // Render with no selection
        const onToggleAll = vi.fn()
        renderWithWorkspaces(workspaces, [], { onToggleAll })

        // Click "전체 선택" — handler is async (handleSelectAllAndLoad)
        const selectAll = screen.getByLabelText('전체 선택')
        await act(async () => {
          fireEvent.click(selectAll)
        })
        expect(onToggleAll).toHaveBeenCalledTimes(1)

        cleanup()

        // Render with all selected
        const onToggleAll2 = vi.fn()
        renderWithWorkspaces(workspaces, workspaces.map(w => w.id), { onToggleAll: onToggleAll2 })

        // "전체 선택" should be checked
        const selectAll2 = screen.getByLabelText('전체 선택') as HTMLInputElement
        expect(selectAll2.checked).toBe(true)

        // Click to uncheck all
        await act(async () => {
          fireEvent.click(selectAll2)
        })
        expect(onToggleAll2).toHaveBeenCalledTimes(1)

        cleanup()
      }),
      { numRuns: 5 },
    )
  })

  it('all individual checkboxes are checked when all IDs are selected', () => {
    fc.assert(
      fc.property(workspaceListArb, (workspaces) => {
        cleanup()
        renderWithWorkspaces(workspaces, workspaces.map(w => w.id))

        for (const ws of workspaces) {
          const checkbox = screen.getByLabelText(ws.name) as HTMLInputElement
          expect(checkbox.checked).toBe(true)
        }

        cleanup()
      }),
      { numRuns: 5 },
    )
  })

  it('no individual checkboxes are checked when selectedIds is empty', () => {
    fc.assert(
      fc.property(workspaceListArb, (workspaces) => {
        cleanup()
        renderWithWorkspaces(workspaces, [])

        for (const ws of workspaces) {
          const checkbox = screen.getByLabelText(ws.name) as HTMLInputElement
          expect(checkbox.checked).toBe(false)
        }

        cleanup()
      }),
      { numRuns: 5 },
    )
  })
})

describe('Property 12: 워크스페이스 선택 시 다음 버튼 활성화', () => {
  it('next button is disabled when 0 selected, enabled when >= 1 selected', () => {
    // Generate random selection subsets
    const selectionArb = workspaceListArb.chain(workspaces => {
      const idsArb = fc.subarray(workspaces.map(w => w.id))
      return idsArb.map(ids => ({ workspaces, selectedIds: ids }))
    })

    fc.assert(
      fc.property(selectionArb, ({ workspaces, selectedIds }) => {
        cleanup()
        renderWithWorkspaces(workspaces, selectedIds)

        const nextButton = screen.getByRole('button', { name: /다음 \(/ })
        if (selectedIds.length === 0) {
          expect(nextButton.hasAttribute('disabled')).toBe(true)
        } else {
          expect(nextButton.hasAttribute('disabled')).toBe(false)
        }

        cleanup()
      }),
      { numRuns: 5 },
    )
  })
})
