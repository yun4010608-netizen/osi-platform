import { AlertCircle } from 'lucide-react'
import { useSearchParams } from 'react-router-dom'
import { useOsiAuth } from '@/contexts/OsiAuthContext'
import { useTeamManagementAccess } from '@/hooks/useTeamManagementAccess'
import { PageHeader } from '@/components/osi/PageHeader'
import { SectionTabs } from '@/components/osi/SectionTabs'
import { SETTINGS_TABS, sectionOf, settingsSections, type SettingsTab } from '@/lib/settings-nav'
import { AuthSettingsTab } from '@/components/settings/AuthSettingsTab'
import { UsersTab } from '@/components/settings/UsersTab'
import { TeamsTab } from '@/components/settings/TeamsTab'
import { BackendSettingsTab } from '@/components/settings/BackendSettingsTab'
import { VCSProviderTab } from '@/components/settings/VCSProviderTab'
import { PolicyTab } from '@/components/settings/PolicyTab'
import { OrgGeneralSection } from '@/components/settings/OrgGeneralSection'
import { OrgMembersTab } from '@/components/org/OrgMembersTab'
import { RunsSettingsTab } from '@/components/settings/RunsSettingsTab'

/** 설정 화면: 주 메뉴의 묶음(조직 · 사용자 · 팀 · 연동 · 런타임 · 정책)마다 제목과 밑줄 탭 */
export default function SettingsPage() {
  const { hasPermission } = useOsiAuth()
  const {
    isOrgAdmin,
    canAccess: canManageTeams,
    loading: teamAccessLoading,
  } = useTeamManagementAccess()
  const [searchParams] = useSearchParams()

  const tabParam = searchParams.get('tab') as SettingsTab | null
  const activeTab: SettingsTab = tabParam && SETTINGS_TABS.includes(tabParam) ? tabParam : 'org'
  const sections = settingsSections({
    isAdmin: hasPermission('user:manage'),
    canReadOrg: hasPermission('org:read'),
    canManageTeams,
  })
  const sectionKey = sectionOf(activeTab)
  const section = sections.find((s) => s.key === sectionKey)

  if (!hasPermission('org:read') && !hasPermission('user:manage')) {
    return (
      <div className="flex flex-col items-center justify-center gap-2 p-12 text-muted-foreground">
        <AlertCircle className="h-8 w-8" />
        <p className="text-sm">접근 권한이 없습니다.</p>
      </div>
    )
  }

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-col gap-4">
        <PageHeader title={section?.title ?? '설정'} description={section?.description} />
        {section && section.tabs.length > 1 && (
          <SectionTabs
            label={`${section.title} 탭`}
            current={activeTab}
            tabs={section.tabs.map((t) => ({ key: t.key, label: t.label, to: `/settings?tab=${t.key}` }))}
          />
        )}
      </div>
      <div>
        {activeTab === 'org' && <OrgGeneralSection />}
        {activeTab === 'members' && <OrgMembersTab />}
        {activeTab === 'runs' && <RunsSettingsTab />}
        {activeTab === 'auth' && <AuthSettingsTab />}
        {activeTab === 'users' && <UsersTab />}
        {activeTab === 'teams' &&
          (canManageTeams ? (
            <TeamsTab isOrgAdmin={isOrgAdmin} canManage={canManageTeams} />
          ) : teamAccessLoading ? (
            <div className="flex items-center justify-center py-12 text-sm text-muted-foreground">
              불러오는 중...
            </div>
          ) : (
            <div className="flex flex-col items-center justify-center gap-2 p-12 text-muted-foreground">
              <AlertCircle className="h-8 w-8" />
              <p className="text-sm">접근 권한이 없습니다.</p>
            </div>
          ))}
        {activeTab === 'backend' && <BackendSettingsTab />}
        {activeTab === 'vcs' && <VCSProviderTab />}
        {activeTab === 'policy' && <PolicyTab />}
      </div>
    </div>
  )
}
