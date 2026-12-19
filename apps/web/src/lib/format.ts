/** ISO 날짜 문자열을 한국어 상대 시간으로 변환 */
export function formatRelativeTime(dateStr: string): string {
  const now = Date.now()
  // 서버가 UTC naive datetime을 보내면 (Z suffix 없음) 브라우저가 로컬로 해석하므로
  // timezone 정보가 없으면 UTC로 간주하여 Z를 붙여준다
  const normalized = dateStr.endsWith('Z') || /[+-]\d{2}:\d{2}$/.test(dateStr)
    ? dateStr
    : dateStr + 'Z'
  const date = new Date(normalized).getTime()
  const diffMs = now - date
  const diffMin = Math.floor(diffMs / 60_000)
  const diffHour = Math.floor(diffMs / 3_600_000)
  const diffDay = Math.floor(diffMs / 86_400_000)

  if (diffMin < 1) return '방금 전'
  if (diffMin < 60) return `${diffMin}분 전`
  if (diffHour < 24) return `${diffHour}시간 전`
  return `${diffDay}일 전`
}
