/**
 * 만료 임박 Badge 표시 여부를 판단한다.
 * expires_at이 현재로부터 7일 이내이고 아직 만료되지 않았으면 true.
 */
export function isExpiringBadge(expiresAt: Date, now: Date = new Date()): boolean {
  const diffMs = expiresAt.getTime() - now.getTime()
  const diffDays = diffMs / (1000 * 60 * 60 * 24)
  return diffDays > 0 && diffDays <= 7
}
