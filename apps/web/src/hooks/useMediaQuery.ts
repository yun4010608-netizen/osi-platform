import { useEffect, useState } from 'react'

/** 미디어 쿼리가 맞는지 (창 크기가 바뀌면 다시 계산) */
export function useMediaQuery(query: string): boolean {
  const [matches, setMatches] = useState(() => typeof window !== 'undefined' && !!window.matchMedia?.(query).matches)
  useEffect(() => {
    const list = window.matchMedia?.(query)
    if (!list) return
    const onChange = () => setMatches(list.matches)
    onChange()
    list.addEventListener('change', onChange)
    return () => list.removeEventListener('change', onChange)
  }, [query])
  return matches
}

/** 사이드바가 서랍이 되는 폭 (Tailwind md 미만) */
export const MOBILE_QUERY = '(max-width: 767px)'

/** React 18 은 inert 를 모르는 속성으로 넘긴다: 켤 때만 빈 문자열로 붙인다 */
export function inertProps(on: boolean): Record<string, string> {
  return on ? { inert: '' } : {}
}
