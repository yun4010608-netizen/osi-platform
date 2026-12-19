type ErrorBody = { detail?: unknown; message?: unknown }

function body(error: unknown): ErrorBody | undefined {
  const err = error as { response?: { data?: ErrorBody } }
  return err?.response?.data
}

/**
 * Extract a user-friendly error message from an Axios-like error response.
 * FastAPI 는 detail 을 문자열, {message, ...} 객체, 검증 오류 목록([{msg}]) 중 하나로 보낸다.
 */
export function getApiErrorMessage(error: unknown, fallback: string): string {
  const data = body(error)
  const detail = data?.detail
  if (typeof detail === 'string' && detail) return detail
  if (detail && typeof detail === 'object' && !Array.isArray(detail)) {
    const message = (detail as { message?: unknown }).message
    if (typeof message === 'string' && message) return message
  }
  if (Array.isArray(detail)) {
    const msgs = detail
      .map((d) => (d && typeof d === 'object' ? (d as { msg?: unknown }).msg : undefined))
      .filter((m): m is string => typeof m === 'string' && m.length > 0)
    if (msgs.length > 0) return msgs.join(', ')
  }
  if (typeof data?.message === 'string' && data.message) return data.message
  return fallback
}

/** Extract HTTP status code from an Axios-like error response */
export function getApiErrorStatus(error: unknown): number | undefined {
  const err = error as { response?: { status?: number } }
  return err?.response?.status
}

/** detail 이 객체일 때 그 안의 값 (예: 409 {message, workspaces}) */
export function getApiErrorDetail<T extends Record<string, unknown>>(error: unknown): Partial<T> | undefined {
  const detail = body(error)?.detail
  return detail && typeof detail === 'object' && !Array.isArray(detail) ? (detail as Partial<T>) : undefined
}
