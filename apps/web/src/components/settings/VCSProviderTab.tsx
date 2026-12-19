import { useState } from 'react'
import { Plus, Github, AlertCircle, Loader2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from '@/components/ui/dialog'
import { useToast } from '@/hooks/use-toast'
import { useVCSProviders } from '@/hooks/useVCSProviders'
import { adminApi } from '@/services/admin-api'
import { VCSProviderCard } from './VCSProviderCard'
import { VCSProviderForm } from './VCSProviderForm'

type ViewState =
  | { mode: 'list' }
  | { mode: 'create' }
  | { mode: 'edit'; providerId: string }

/** VCS 연동 탭 */
export function VCSProviderTab() {
  const { providers, loading, error } = useVCSProviders()
  const { toast } = useToast()
  const [view, setView] = useState<ViewState>({ mode: 'list' })
  const [manifestDialogOpen, setManifestDialogOpen] = useState(false)
  const [orgName, setOrgName] = useState('')
  const [preparing, setPreparing] = useState(false)

  const handleBack = () => setView({ mode: 'list' })

  const handleManifestFlow = async () => {
    if (!orgName.trim()) return
    setPreparing(true)
    try {
      const callbackUrl = `${window.location.origin}/settings/vcs/callback`
      const { data } = await adminApi.prepareManifest(orgName.trim(), callbackUrl)

      // state를 sessionStorage에 저장 (콜백 페이지에서 사용)
      sessionStorage.setItem('vcs_manifest_state', data.state)

      // 현재 페이지에서 hidden form을 만들어 GitHub으로 POST submit
      // 일반 form submit은 브라우저 네비게이션이므로 GitHub 쿠키가 정상 전달됨
      const form = document.createElement('form')
      form.method = 'POST'
      form.action = data.redirect_url
      form.style.display = 'none'

      const input = document.createElement('input')
      input.type = 'hidden'
      input.name = 'manifest'
      input.value = data.manifest
      form.appendChild(input)

      document.body.appendChild(form)
      form.submit()
      // 브라우저가 GitHub으로 이동하므로 이후 코드는 실행되지 않음
    } catch {
      toast({ variant: 'destructive', title: 'Manifest Flow 시작에 실패했습니다.' })
      setPreparing(false)
    }
  }

  if (view.mode === 'create') {
    return <VCSProviderForm onBack={handleBack} />
  }

  if (view.mode === 'edit') {
    return <VCSProviderForm providerId={view.providerId} onBack={handleBack} />
  }

  if (loading) {
    return (
      <div className="grid gap-4 pt-4 sm:grid-cols-2 lg:grid-cols-3">
        {Array.from({ length: 3 }).map((_, i) => (
          <Skeleton key={i} className="h-32 w-full" />
        ))}
      </div>
    )
  }

  if (error) {
    return (
      <div className="flex flex-col items-center justify-center gap-2 py-12 text-muted-foreground">
        <AlertCircle className="h-8 w-8" />
        <p className="text-sm">{error}</p>
      </div>
    )
  }

  return (
    <>
      <section aria-labelledby="vcs-h" className="overflow-hidden rounded-card border bg-card">
        <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
          <div className="flex flex-col gap-0.5">
            <h2 id="vcs-h" className="text-base font-semibold">{`VCS 프로바이더 ${providers.length}`}</h2>
            <span className="text-xs text-muted-foreground">
              GitHub App 으로 저장소를 읽고, push · PR 에 맞춰 Run 을 만들고, 결과를 커밋 상태로 남깁니다.
            </span>
          </div>
          <div className="flex gap-2">
            <Button size="sm" onClick={() => setManifestDialogOpen(true)}>
              <Github className="h-4 w-4" />
              GitHub App 자동 생성
            </Button>
            <Button size="sm" variant="outline" onClick={() => setView({ mode: 'create' })}>
              <Plus className="h-4 w-4" strokeWidth={2} />
              수동 등록
            </Button>
          </div>
        </div>
        {providers.length === 0 ? (
          <p className="border-t border-line-soft px-5 py-12 text-center text-sm text-muted-foreground dark:border-border">
            등록된 VCS Provider가 없습니다.
          </p>
        ) : (
          <ul>
            {providers.map(provider => (
              <li key={provider.id} className="border-t border-line-soft dark:border-border">
                <VCSProviderCard
                  provider={provider}
                  onClick={() => setView({ mode: 'edit', providerId: provider.id })}
                />
              </li>
            ))}
          </ul>
        )}
      </section>

      {/* GitHub App Manifest Flow 다이얼로그 */}
      <Dialog open={manifestDialogOpen} onOpenChange={setManifestDialogOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>GitHub App 자동 생성</DialogTitle>
            <DialogDescription>
              GitHub 조직 또는 개인 계정 이름을 입력하면 GitHub 페이지에서 앱을 만들고, 필요한 정보가 자동으로 등록됩니다. 조직인지 개인 계정인지는 서버가 알아서 구분합니다.
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-2 py-2">
            <Label htmlFor="manifest-org">GitHub 조직 또는 개인 계정 이름</Label>
            <Input
              id="manifest-org"
              value={orgName}
              onChange={(e) => setOrgName(e.target.value)}
              placeholder="my-org 또는 my-username"
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault()
                  handleManifestFlow()
                }
              }}
            />
            <p className="text-xs text-muted-foreground">
              조직이면 Owner 또는 App 생성 권한이, 개인 계정이면 그 계정으로 로그인한 상태가 필요합니다. 앱이 요청하는 권한: contents · metadata 읽기, pull requests · commit statuses 쓰기.
            </p>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setManifestDialogOpen(false)} disabled={preparing}>
              취소
            </Button>
            <Button onClick={handleManifestFlow} disabled={preparing || !orgName.trim()}>
              {preparing && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
              GitHub에서 앱 생성
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
