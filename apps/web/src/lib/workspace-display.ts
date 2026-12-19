import type { Workspace } from '@/types'

/** 저장소 URL → "owner/repo" */
export function repoLabel(url?: string): string {
  if (!url) return ''
  return url
    .replace(/^https?:\/\/[^/]+\//, '')
    .replace(/^git@[^:]+:/, '')
    .replace(/\.git$/, '')
}

/** 워크스페이스 출처: "owner/repo · 경로 · 브랜치". VCS 가 없으면 CLI 기반이라고 적는다. */
export function workspaceSource(ws: Pick<Workspace, 'vcs_repo_url' | 'working_directory' | 'vcs_branch'>): string {
  const repo = repoLabel(ws.vcs_repo_url)
  if (!repo) return 'CLI 기반 · VCS 연결 없음'
  return [repo, ws.working_directory, ws.vcs_branch].filter(Boolean).join(' · ')
}
