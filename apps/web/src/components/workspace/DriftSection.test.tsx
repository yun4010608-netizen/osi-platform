import { describe, test, expect } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { DriftSection } from './RunInlineDetail'
import type { Run } from '@/types'

function runWith(plan_summary: Run['plan_summary']): Run {
  return { id: 'r1', plan_summary } as Run
}

describe('DriftSection', () => {
  test('드리프트가 없으면 그리지 않는다', () => {
    const { container } = render(<DriftSection run={runWith({ additions: 0, changes: 0, destructions: 0, resources: [] })} />)
    expect(container.innerHTML).toBe('')
  })

  test('밖에서 바뀐 리소스를 보여 주고, 민감 값은 가린다', () => {
    render(
      <DriftSection
        run={runWith({
          additions: 1,
          changes: 0,
          destructions: 0,
          resources: [{ address: 'local_sensitive_file.token', type: 'local_sensitive_file', name: 'token', action: 'create' }],
          drift: [
            {
              address: 'local_sensitive_file.token',
              type: 'local_sensitive_file',
              name: 'token',
              action: 'delete',
              attribute_changes: [{ attribute: 'content', old_value: 'example-token', new_value: undefined, is_sensitive: true }],
            },
            {
              address: 'aws_s3_bucket.b',
              type: 'aws_s3_bucket',
              name: 'b',
              action: 'update',
              attribute_changes: [{ attribute: 'tags', old_value: { team: 'a' }, new_value: { team: 'console' } }],
            },
          ],
        })}
      />,
    )
    expect(screen.getByRole('heading', { name: '드리프트 2' })).toBeTruthy()
    expect(screen.getByText('밖에서 삭제됨')).toBeTruthy()
    expect(screen.getByText('밖에서 바뀜 · 속성 1')).toBeTruthy()
    // 이 Plan 이 다시 만드는 리소스에만 붙는다
    expect(screen.getAllByText('리소스 변경에도 있음')).toHaveLength(1)

    fireEvent.click(screen.getByRole('button', { name: /local_sensitive_file\.token/ }))
    expect(screen.getByRole('columnheader', { name: '저장된 state' })).toBeTruthy()
    expect(screen.getByRole('columnheader', { name: '지금 실제' })).toBeTruthy()
    expect(screen.getByText('(민감 값)')).toBeTruthy()
    expect(screen.queryByText(/example-token/)).toBeNull()
  })
})
