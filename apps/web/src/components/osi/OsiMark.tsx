interface OsiMarkProps {
  size?: number
  /** signal: 어두운 면 위 (라임 바탕). ink: 밝은 면 위 (먹색 바탕). */
  tone?: 'signal' | 'ink'
  className?: string
}

/** OSI 마크: 세 막대는 코드 · Plan · 인프라가 차례로 쌓이는 모양 */
export function OsiMark({ size = 28, tone = 'signal', className }: OsiMarkProps) {
  const bg = tone === 'signal' ? '#C5F24A' : '#12161C'
  const bar = tone === 'signal' ? '#0E1116' : '#C5F24A'
  return (
    <svg width={size} height={size} viewBox="0 0 28 28" aria-hidden="true" className={className}>
      <rect width="28" height="28" rx="7" fill={bg} />
      <rect x="7" y="7.5" width="6" height="3" rx="1.5" fill={bar} />
      <rect x="7" y="12.5" width="10" height="3" rx="1.5" fill={bar} />
      <rect x="7" y="17.5" width="14" height="3" rx="1.5" fill={bar} />
    </svg>
  )
}
