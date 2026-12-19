/**
 * Property 18: 마이그레이션 진행 상태 표시
 *
 * **Validates: Requirements 13.1, 13.4**
 *
 * For any in-progress migration job status response, the Migration UI shall display:
 * - Overall progress (completed/total)
 * - Per-workspace status
 * - Error messages for failed workspaces
 */
import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, screen, waitFor, cleanup } from '@testing-library/react'
import * as fc from 'fast-check'
import { MigrationProgressStep } from '../src/components/migration/MigrationProgressStep'
import type { JobStatusResponse, MigrationStatus } from '../src/types/migration'

/* ── mock migration API ──────────────────────────────── */
const mockGetJobStatus = vi.fn()
const mockGetJobReport = vi.fn()

vi.mock('@/services/migration-api', () => ({
  migrationApi: {
    getJobStatus: (...args: unknown[]) => mockGetJobStatus(...args),
    getJobReport: (...args: unknown[]) => mockGetJobReport(...args),
  },
}))

afterEach(() => {
  cleanup()
  mockGetJobStatus.mockReset()
  mockGetJobReport.mockReset()
})

const statusArb = fc.constantFrom<MigrationStatus>('pending', 'in_progress', 'completed', 'failed')

const workspaceResultArb = fc.record({
  workspace_id: fc.stringMatching(/^ws-[a-zA-Z0-9]{8}$/),
  workspace_name: fc.stringMatching(/^[a-zA-Z][a-zA-Z0-9_-]{0,14}$/),
  status: statusArb,
  state_versions_migrated: fc.integer({ min: 0, max: 10 }),
  variables_migrated: fc.integer({ min: 0, max: 20 }),
  runs_migrated: fc.integer({ min: 0, max: 5 }),
  error: fc.option(fc.stringMatching(/^[a-zA-Z0-9 ]{1,30}$/), { nil: undefined }),
})

const jobStatusArb: fc.Arbitrary<JobStatusResponse> = fc.record({
  id: fc.constant('job-123'),
  tfc_organization: fc.constant('test-org'),
  status: fc.constantFrom<MigrationStatus>('in_progress', 'pending'),
  total_workspaces: fc.integer({ min: 1, max: 10 }),
  completed_workspaces: fc.integer({ min: 0, max: 10 }),
  failed_workspaces: fc.constant(0),
  skipped_workspaces: fc.constant(0),
  workspace_results: fc.array(workspaceResultArb, { minLength: 1, maxLength: 5 })
    .map(results => {
      // Ensure unique workspace names
      const seen = new Set<string>()
      return results.filter(r => {
        if (seen.has(r.workspace_name)) return false
        seen.add(r.workspace_name)
        return true
      })
    })
    .filter(results => results.length > 0),
  created_at: fc.constant('2026-01-01T00:00:00Z'),
}).map(job => ({
  ...job,
  total_workspaces: Math.max(job.total_workspaces, job.workspace_results.length),
  completed_workspaces: Math.min(job.completed_workspaces, job.total_workspaces),
}))

describe('Property 18: 마이그레이션 진행 상태 표시', () => {
  it('displays progress, per-workspace status, and error messages for any job status', async () => {
    await fc.assert(
      fc.asyncProperty(jobStatusArb, async (jobStatus) => {
        cleanup()
        mockGetJobStatus.mockResolvedValue({ data: jobStatus })
        mockGetJobReport.mockResolvedValue({ data: null })

        render(<MigrationProgressStep jobId="job-123" />)

        await waitFor(() => {
          const expectedPercent = jobStatus.total_workspaces > 0
            ? Math.round(((jobStatus.completed_workspaces + jobStatus.failed_workspaces + jobStatus.skipped_workspaces) / jobStatus.total_workspaces) * 100)
            : 0
          expect(screen.getByText(`진행률: ${expectedPercent}%`)).toBeDefined()
        })

        for (const result of jobStatus.workspace_results) {
          const wsEl = screen.getByTestId(`ws-result-${result.workspace_name}`)
          expect(wsEl).toBeDefined()
          expect(wsEl.textContent).toContain(result.workspace_name)

          if (result.error) {
            expect(wsEl.textContent).toContain(result.error)
          }
        }

        cleanup()
      }),
      { numRuns: 5 },
    )
  })
})
