import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Sidebar } from './Sidebar'
import { Header } from './Header'
import { useOrganization } from '@/hooks/useOrganization'
import { BreadcrumbProvider } from '@/contexts/BreadcrumbContext'
import { MOBILE_QUERY, inertProps, useMediaQuery } from '@/hooks/useMediaQuery'

interface AppLayoutProps {
  children: ReactNode
}

/**
 * 셸: 관제 레일(사이드바 240) + 상단 바(68) + 작업 면 (최대 1280, 좌우 여백 32, 모바일 16).
 * 워크스페이스·프로젝트의 하위 메뉴는 화면 안 탭으로 둔다 (사이드바는 늘 주 메뉴).
 */
export function AppLayout({ children }: AppLayoutProps) {
  const [sidebarOpen, setSidebarOpen] = useState(false)
  const { org } = useOrganization()
  const mobile = useMediaQuery(MOBILE_QUERY)
  const menuButtonRef = useRef<HTMLButtonElement>(null)
  const wasOpen = useRef(false)

  // 모바일 서랍을 닫으면 포커스를 메뉴 버튼으로 돌려준다
  useEffect(() => {
    if (wasOpen.current && !sidebarOpen && mobile) menuButtonRef.current?.focus()
    wasOpen.current = sidebarOpen
  }, [sidebarOpen, mobile])

  return (
    <BreadcrumbProvider>
    <div className="flex h-screen overflow-hidden bg-background">
      <a
        href="#main"
        className="sr-only z-[60] rounded-md bg-card px-3 py-2 text-sm font-medium text-foreground shadow focus:not-sr-only focus:fixed focus:left-3 focus:top-3"
      >
        본문으로 건너뛰기
      </a>
      <Sidebar org={org} open={sidebarOpen} mobile={mobile} onClose={() => setSidebarOpen(false)} />

      {/* 모바일 서랍이 열려 있으면 뒤쪽은 키보드·화면 읽기에서 뺀다 (포커스가 서랍 안에 머물게) */}
      <div className="flex min-w-0 flex-1 flex-col overflow-hidden" {...inertProps(mobile && sidebarOpen)}>
        <Header orgName={org?.name} menuButtonRef={menuButtonRef} onToggleSidebar={() => setSidebarOpen((prev) => !prev)} />

        <main id="main" tabIndex={-1} className="flex-1 overflow-y-auto focus:outline-none">
          <div className="w-full max-w-content px-4 pb-14 pt-7 md:px-8">{children}</div>
        </main>
      </div>
    </div>
    </BreadcrumbProvider>
  )
}
