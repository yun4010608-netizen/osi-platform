/**
 * Property 13: 대상 프로젝트 자동 매칭
 *
 * **Validates: Requirements 9.2**
 *
 * For any TFC project name and Platform project list, if a Platform project with the
 * same name exists, it should be auto-selected (pre-select).
 */
import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, cleanup, waitFor } from '@testing-library/react'
import * as fc from 'fast-check'
import { TargetProjectStep } from '../src/components/migration/TargetProjectStep'
import type { Project } from '../src/types'

afterEach(() => {
  cleanup()
})

const projectNameArb = fc.stringMatching(/^[a-zA-Z][a-zA-Z0-9_-]{0,14}$/)

const platformProjectArb = (name: string) => ({
  id: `proj-${name}`,
  organization_id: 'org-1',
  name,
  default_role_arn: null,
  workspace_count: 0,
  team_count: 0,
  created_at: '2024-01-01T00:00:00Z',
  updated_at: '2024-01-01T00:00:00Z',
} as Project)

describe('Property 13: 대상 프로젝트 자동 매칭', () => {
  it('auto-selects platform project when name matches TFC project name', async () => {
    const testCaseArb = projectNameArb.chain(tfcName => {
      // Generate a list of platform projects, some of which may match
      const otherNamesArb = fc.array(
        projectNameArb.filter(n => n !== tfcName),
        { minLength: 0, maxLength: 3 },
      )
      const includeMatchArb = fc.boolean()

      return fc.tuple(fc.constant(tfcName), otherNamesArb, includeMatchArb)
    })

    await fc.assert(
      fc.asyncProperty(testCaseArb, async ([tfcName, otherNames, includeMatch]) => {
        cleanup()

        const uniqueNames = [...new Set(otherNames)]
        const platformProjects = uniqueNames.map(n => platformProjectArb(n))
        if (includeMatch) {
          platformProjects.push(platformProjectArb(tfcName))
        }

        const onSelect = vi.fn()
        const onStart = vi.fn()

        render(
          <TargetProjectStep
            tfcProjectName={tfcName}
            selectedWorkspaceCount={3}
            platformProjects={platformProjects}
            targetProjectId=""
            onSelect={onSelect}
            onStart={onStart}
          />
        )

        // Wait for useEffect to fire
        await waitFor(() => {
          if (includeMatch) {
            // Should auto-select the matching project
            expect(onSelect).toHaveBeenCalledWith(`proj-${tfcName}`)
          } else {
            // No match — onSelect should not be called
            expect(onSelect).not.toHaveBeenCalled()
          }
        })

        cleanup()
      }),
      { numRuns: 5 },
    )
  })
})
