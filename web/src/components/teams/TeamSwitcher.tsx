import { lazy, Suspense } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { setTeamScope, useTeamScope } from '../../lib/teamScope'
import { projectListQueryOptions } from '../../queries/projects'
import { teamListQueryOptions } from '../../queries/teams'
import { TeamRoleBadge } from './TeamRoleBadge'

// Only shown with two or more teams, so the popover code loads on demand.
const OrgSwitcher = lazy(() =>
  import('./OrgSwitcher').then((m) => ({ default: m.OrgSwitcher })),
)

const ALL = '__all__'

// Shell team and project switcher. The choice is sent as cookies the server
// uses to narrow every list, so changing it refetches everything.
export function TeamSwitcher() {
  const t = useUntypedNamespaceT('teams')
  const qc = useQueryClient()
  const scope = useTeamScope()
  const { data: teams } = useQuery(teamListQueryOptions())
  const { data: projects } = useQuery(projectListQueryOptions())

  // With one team the role has no switcher to sit beside; the account menu shows it.
  if (!teams || teams.length < 2) return null
  const current = teams.find((tm) => tm.id === scope.team)
  const teamProjects = (projects ?? []).filter(
    (p) => scope.team === '' || p.org_id === scope.team,
  )
  const apply = (team: string, project: string) => {
    setTeamScope({ team, project })
    void qc.invalidateQueries()
  }

  return (
    <div className="flex min-w-0 items-center gap-2">
      <Suspense fallback={null}>
        <OrgSwitcher
          teams={teams}
          value={scope.team}
          onChange={(next) => {
            apply(next, '')
          }}
        />
      </Suspense>
      {teamProjects.length > 0 && (
        <Select
          value={scope.project === '' ? ALL : scope.project}
          onValueChange={(next) => {
            apply(scope.team, !next || next === ALL ? '' : next)
          }}
        >
          <SelectTrigger
            size="sm"
            className="w-36 shrink-0"
            aria-label={t('switcher.project')}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL}>{t('switcher.allProjects')}</SelectItem>
            {teamProjects.map((p) => (
              <SelectItem key={p.id} value={p.id}>
                {p.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}
      {current?.role ? (
        <span className="hidden @[90rem]:inline-flex">
          <TeamRoleBadge role={current.role} />
        </span>
      ) : null}
    </div>
  )
}
