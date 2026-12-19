import { useMemo } from 'react'

interface StateDiffViewerProps {
  oldContent: Record<string, unknown>
  newContent: Record<string, unknown>
  oldVersionLabel: string
  newVersionLabel: string
}

/* ------------------------------------------------------------------ */
/*  Simple LCS-based line diff (upgradeable to react-diff-viewer)     */
/* ------------------------------------------------------------------ */

type LineType = 'equal' | 'added' | 'removed'

interface DiffLine {
  type: LineType
  oldLineNo?: number
  newLineNo?: number
  value: string
}

/**
 * Compute the Longest Common Subsequence table for two string arrays.
 * Returns a 2-D table where lcs[i][j] = length of LCS of a[0..i-1] and b[0..j-1].
 */
function buildLcsTable(a: string[], b: string[]): number[][] {
  const m = a.length
  const n = b.length
  const table: number[][] = Array.from({ length: m + 1 }, () => new Array<number>(n + 1).fill(0))

  for (let i = 1; i <= m; i++) {
    for (let j = 1; j <= n; j++) {
      if (a[i - 1] === b[j - 1]) {
        table[i][j] = table[i - 1][j - 1] + 1
      } else {
        table[i][j] = Math.max(table[i - 1][j], table[i][j - 1])
      }
    }
  }
  return table
}

/** Back-track the LCS table to produce a list of diff lines. */
function computeDiff(oldLines: string[], newLines: string[]): DiffLine[] {
  const table = buildLcsTable(oldLines, newLines)
  const result: DiffLine[] = []

  let i = oldLines.length
  let j = newLines.length

  while (i > 0 || j > 0) {
    if (i > 0 && j > 0 && oldLines[i - 1] === newLines[j - 1]) {
      result.push({ type: 'equal', oldLineNo: i, newLineNo: j, value: oldLines[i - 1] })
      i--
      j--
    } else if (j > 0 && (i === 0 || table[i][j - 1] >= table[i - 1][j])) {
      result.push({ type: 'added', newLineNo: j, value: newLines[j - 1] })
      j--
    } else {
      result.push({ type: 'removed', oldLineNo: i, value: oldLines[i - 1] })
      i--
    }
  }

  return result.reverse()
}

/* ------------------------------------------------------------------ */
/*  Styling helpers                                                    */
/* ------------------------------------------------------------------ */

const lineStyles: Record<LineType, string> = {
  equal: '',
  added: 'bg-green-100 dark:bg-green-950/40 text-green-800 dark:text-green-300',
  removed: 'bg-red-100 dark:bg-red-950/40 text-red-800 dark:text-red-300',
}

const gutterStyles: Record<LineType, string> = {
  equal: 'text-muted-foreground',
  added: 'text-green-600 dark:text-green-400 bg-green-50 dark:bg-green-950/20',
  removed: 'text-red-600 dark:text-red-400 bg-red-50 dark:bg-red-950/20',
}

function linePrefix(type: LineType): string {
  if (type === 'added') return '+'
  if (type === 'removed') return '-'
  return ' '
}

/* ------------------------------------------------------------------ */
/*  Component                                                          */
/* ------------------------------------------------------------------ */

/**
 * Side-by-side diff viewer for two JSON state versions.
 *
 * Currently uses a lightweight LCS-based diff implementation.
 * Can be upgraded to `react-diff-viewer-continued` once installed (Task 10.1).
 */
export function StateDiffViewer({
  oldContent,
  newContent,
  oldVersionLabel,
  newVersionLabel,
}: StateDiffViewerProps) {
  const diffLines = useMemo(() => {
    const oldStr = JSON.stringify(oldContent, null, 2)
    const newStr = JSON.stringify(newContent, null, 2)
    return computeDiff(oldStr.split('\n'), newStr.split('\n'))
  }, [oldContent, newContent])

  /* Build paired rows for side-by-side display */
  const rows = useMemo(() => {
    const paired: {
      left: { lineNo?: number; value: string; type: LineType } | null
      right: { lineNo?: number; value: string; type: LineType } | null
    }[] = []

    for (const line of diffLines) {
      if (line.type === 'equal') {
        paired.push({
          left: { lineNo: line.oldLineNo, value: line.value, type: 'equal' },
          right: { lineNo: line.newLineNo, value: line.value, type: 'equal' },
        })
      } else if (line.type === 'removed') {
        paired.push({
          left: { lineNo: line.oldLineNo, value: line.value, type: 'removed' },
          right: null,
        })
      } else {
        paired.push({
          left: null,
          right: { lineNo: line.newLineNo, value: line.value, type: 'added' },
        })
      }
    }

    return paired
  }, [diffLines])

  const hasChanges = diffLines.some((l) => l.type !== 'equal')

  return (
    <div className="flex flex-col h-full" data-testid="state-diff-viewer">
      {/* Column headers */}
      <div className="grid grid-cols-2 border-b text-sm font-medium">
        <div className="px-4 py-2 border-r bg-red-50/50 dark:bg-red-950/10 truncate">
          {oldVersionLabel}
        </div>
        <div className="px-4 py-2 bg-green-50/50 dark:bg-green-950/10 truncate">
          {newVersionLabel}
        </div>
      </div>

      {/* No changes message */}
      {!hasChanges && (
        <div className="flex items-center justify-center py-12 text-sm text-muted-foreground">
          두 버전의 내용이 동일합니다.
        </div>
      )}

      {/* Diff rows */}
      {hasChanges && (
        <div className="flex-1 overflow-auto font-mono text-xs leading-relaxed">
          {rows.map((row, idx) => (
            <div key={idx} className="grid grid-cols-2 min-w-0">
              {/* Left (old) */}
              <div
                className={`flex border-r min-w-0 ${row.left ? lineStyles[row.left.type] : ''}`}
              >
                <span
                  className={`shrink-0 w-10 text-right pr-2 select-none border-r ${
                    row.left ? gutterStyles[row.left.type] : ''
                  }`}
                >
                  {row.left?.lineNo ?? ''}
                </span>
                <span className="shrink-0 w-4 text-center select-none">
                  {row.left ? linePrefix(row.left.type) : ''}
                </span>
                <span className="whitespace-pre overflow-hidden text-ellipsis px-1">
                  {row.left?.value ?? ''}
                </span>
              </div>

              {/* Right (new) */}
              <div className={`flex min-w-0 ${row.right ? lineStyles[row.right.type] : ''}`}>
                <span
                  className={`shrink-0 w-10 text-right pr-2 select-none border-r ${
                    row.right ? gutterStyles[row.right.type] : ''
                  }`}
                >
                  {row.right?.lineNo ?? ''}
                </span>
                <span className="shrink-0 w-4 text-center select-none">
                  {row.right ? linePrefix(row.right.type) : ''}
                </span>
                <span className="whitespace-pre overflow-hidden text-ellipsis px-1">
                  {row.right?.value ?? ''}
                </span>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
