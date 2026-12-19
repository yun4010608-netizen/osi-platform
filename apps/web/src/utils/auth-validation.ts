/**
 * Frontend 인증 설정 유효성 검증 유틸리티.
 *
 * Backend EmailWhitelistValidator와 동일한 로직을 Frontend에서 제공한다.
 */

/** 이메일 형식: user@domain.tld (최소 2자 TLD) */
const EMAIL_REGEX = /^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$/

/** 도메인 형식: @domain.tld (최소 2자 TLD) */
const DOMAIN_REGEX = /^@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$/

export interface OAuthSettingsInput {
  enabled: boolean
  client_id: string
  client_secret: string
}

/**
 * OAuth 설정 유효성 검증.
 * enabled=true이면 client_id와 client_secret이 비어있지 않아야 한다.
 */
export function validateOAuthSettings(config: OAuthSettingsInput): boolean {
  if (!config.enabled) {
    return true
  }
  return config.client_id.trim().length > 0 && config.client_secret.trim().length > 0
}

/**
 * 이메일이 화이트리스트에 포함되는지 검증한다.
 * - 빈 화이트리스트: 모든 이메일 허용
 * - @domain.com 형식: 도메인 매칭
 * - user@domain.com 형식: 정확한 이메일 매칭
 */
export function validateEmailWhitelist(email: string, whitelist: string[]): boolean {
  if (whitelist.length === 0) {
    return true
  }

  const emailLower = email.toLowerCase().trim()

  for (const entry of whitelist) {
    const entryLower = entry.toLowerCase().trim()

    if (entryLower.startsWith('@')) {
      // 도메인 매칭: @domain.com 형식
      if (emailLower.endsWith(entryLower)) {
        return true
      }
    } else {
      // 정확한 이메일 매칭
      if (emailLower === entryLower) {
        return true
      }
    }
  }

  return false
}

/**
 * 화이트리스트 항목의 형식이 유효한지 검증한다.
 * 유효한 형식: user@domain.com (이메일) 또는 @domain.com (도메인)
 */
export function validateEmailFormat(entry: string): boolean {
  const trimmed = entry.trim()
  if (!trimmed) {
    return false
  }

  if (trimmed.startsWith('@')) {
    return DOMAIN_REGEX.test(trimmed)
  }
  return EMAIL_REGEX.test(trimmed)
}
