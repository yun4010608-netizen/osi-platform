/**
 * Property 10: TFC 프로젝트 목록 렌더링
 *
 * **Validates: Requirements 7.1, 7.3**
 *
 * For any TFC project list response, the Migration UI shall render each project
 * as a selectable item with the project name and workspace count.
 */
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor, cleanup } from '@testing-library/react'
import * as fc from 'fast-check'
import { ProjectSelectStep } from '../src/components/migration/ProjectSelectStep'
import type { TFCProject } from '../src/types/migration'

/* ── mock migration API ──────────────────────────────── */
const mockListProjects = vi.fn()

vi.mock('@/services/migration-api', () => ({
  migrationApi: {
    listProjects: (...args: unknown[]) => mockListProjects(...args),
  },
}))

beforeEach(() => {
  mockListProjects.mockReset()
})

afterEach(() => {
  cleanup()
})

const tfcProjectArb = fc.record({
  id: fc.uuid(),
  name: fc.stringMatching(/^[a-zA-Z][a-zA-Z0-9_-]{0,19}$/),
  description: fc.stringMatching(/^[a-zA-Z0-9 ]{0,30}$/),
  workspace_count: fc.integer({ min: 0, max: 100 }),
})

describe('Property 10: TFC 프로젝트 목록 렌더링', () => {
  it('renders each project with name and workspace count', async () => {
    const projectListArb = fc.array(tfcProjectArb, { minLength: 1, maxLength: 5 })
      .map(projects => {
        // Ensure unique IDs
        const seen = new Set<string>()
        return projects.filter(p => {
          if (seen.has(p.id)) return false
          seen.add(p.id)
          return true
        })
      })
      .filter(projects => projects.length > 0)

    await fc.assert(
      fc.asyncProperty(projectListArb, async (projects: TFCProject[]) => {
        cleanup()
        mockListProjects.mockResolvedValue({ data: { projects, total: projects.length } })

        const onSelect = vi.fn()
        const onNext = vi.fn()

        render(
          <ProjectSelectStep
            apiKey="test-api-key"
            organization="test-org"
            selectedProject={null}
            onSelect={onSelect}
            onNext={onNext}
          />
        )

        await waitFor(() => {
          for (const project of projects) {
            const el = screen.getByTestId(`project-${project.id}`)
            expect(el).toBeDefined()
            expect(el.textContent).toContain(project.name)
            expect(el.textContent).toContain(`${project.workspace_count}`)
          }
        })

        cleanup()
      }),
      { numRuns: 5 },
    )
  })
})
