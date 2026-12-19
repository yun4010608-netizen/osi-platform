/* eslint-disable react-refresh/only-export-components */
import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'

/** 상단 경로 한 칸. to 가 있으면 링크, 마지막 칸은 지금 화면이다. */
export interface Crumb {
  label: string
  to?: string
  mono?: boolean
}

interface BreadcrumbValue {
  crumbs: Crumb[] | null
  setCrumbs: (crumbs: Crumb[] | null) => void
}

const BreadcrumbContext = createContext<BreadcrumbValue>({ crumbs: null, setCrumbs: () => {} })

export function BreadcrumbProvider({ children }: { children: ReactNode }) {
  const [crumbs, setCrumbs] = useState<Crumb[] | null>(null)
  const value = useMemo(() => ({ crumbs, setCrumbs }), [crumbs])
  return <BreadcrumbContext.Provider value={value}>{children}</BreadcrumbContext.Provider>
}

/** 상단 경로에 보일 칸 (Header 가 읽는다) */
export function useBreadcrumbs(): Crumb[] | null {
  return useContext(BreadcrumbContext).crumbs
}

/**
 * 화면이 자기 경로를 알린다 (예: 워크스페이스 › aws-ops › run_…). 화면을 떠나면 지운다.
 * 이름이 아직 없으면(불러오는 중) null 을 주면 Header 가 기본 구역 이름을 쓴다.
 */
export function useSetBreadcrumbs(crumbs: Crumb[] | null) {
  const { setCrumbs } = useContext(BreadcrumbContext)
  const key = JSON.stringify(crumbs)
  useEffect(() => {
    setCrumbs(crumbs)
    return () => setCrumbs(null)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, setCrumbs])
}
