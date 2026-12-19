import { Users, FolderOpen } from 'lucide-react'
import { Card, CardHeader, CardTitle, CardDescription, CardContent } from '@/components/ui/card'
import type { Team } from '@/types'

interface TeamCardProps {
  team: Team
  onClick: () => void
}

/** 팀 카드 */
export function TeamCard({ team, onClick }: TeamCardProps) {
  return (
    <Card
      className="cursor-pointer transition-colors hover:border-primary/50 hover:shadow-md"
      onClick={onClick}
    >
      <CardHeader className="pb-2">
        <CardTitle className="text-base">{team.name}</CardTitle>
        {team.description && (
          <CardDescription className="line-clamp-2">{team.description}</CardDescription>
        )}
      </CardHeader>
      <CardContent>
        <div className="flex items-center gap-4 text-sm text-muted-foreground">
          <span className="flex items-center gap-1">
            <Users className="h-4 w-4" />
            멤버 {team.members.length}명
          </span>
          <span className="flex items-center gap-1">
            <FolderOpen className="h-4 w-4" />
            프로젝트 {team.project_count}개
          </span>
        </div>
      </CardContent>
    </Card>
  )
}
