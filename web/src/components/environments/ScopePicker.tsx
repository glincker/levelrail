import { lazy, Suspense, useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  ChevronDownGlassIcon,
  FolderGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { cn } from '@/lib/utils'
import { useExperimentalFeatures } from '../../hooks/useExperimental'
import { isFeatureVisible } from '../../lib/experimental'
import {
  activateEnvironmentScope,
  setEnvironmentScope,
  useEnvironmentScope,
} from '../../lib/environmentScope'
import { defaultEnvironmentFor, environmentsFor } from '../../lib/scopeChoices'
import { setProjectScope, useProjectScope } from '../../lib/projectScope'
import { useGlobalEnvironments } from '../../queries/globalEnvironments'
import { projectListQueryOptions } from '../../queries/projects'
import { teamListQueryOptions } from '../../queries/teams'
import { setTeamScope, useTeamScope } from '../../lib/teamScope'
import { setOrgSwitcherOpen, useOrgSwitcherOpen } from '@/lib/orgSwitcherStore'
import { TeamRoleBadge } from '../teams/TeamRoleBadge'
import { TruncatedText } from '@/components/ui/TruncatedText'

// Only needed with two or more teams, so the list loads on demand.
const OrgList = lazy(() =>
  import('../teams/OrgSwitcher').then((m) => ({ default: m.OrgList })),
)

function Row({
  active,
  onClick,
  children,
}: {
  active: boolean
  onClick: () => void
  children: React.ReactNode
}) {
  return (
    <button
      type="button"
      role="option"
      aria-selected={active}
      onClick={onClick}
      className={cn(
        'flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-muted',
        active && 'bg-muted font-medium',
      )}
    >
      <span className="truncate">{children}</span>
      {active ? <CheckGlassIcon aria-hidden="true" className="size-5" /> : null}
    </button>
  )
}

/** ScopePicker is the top bar's one Team > Project > Environment choice; setups with nothing to choose never see it. */
export function ScopePicker() {
  const { t } = useTranslation('environments')
  const { t: tTeams } = useTranslation('teams')
  const qc = useQueryClient()
  const [open, setOpen] = useState(false)
  const wanted = useOrgSwitcherOpen()
  const enabled = isFeatureVisible(
    'global-environments',
    useExperimentalFeatures(),
  )
  const envScope = useEnvironmentScope()
  const projectScope = useProjectScope()
  const teamScope = useTeamScope()
  const projects = useQuery({ ...projectListQueryOptions(), retry: false }).data
  const teams = useQuery({ ...teamListQueryOptions(), retry: false }).data
  const environments = useGlobalEnvironments(enabled).data

  useEffect(() => {
    activateEnvironmentScope(enabled)
  }, [enabled])

  // Older sessions stored a second project filter in a cookie, which also hid
  // the other projects from this list: fold it into the page scope.
  useEffect(() => {
    if (teamScope.project === '') return
    if (projectScope === '') setProjectScope(teamScope.project)
    setTeamScope({ team: teamScope.team, project: '' })
    void qc.invalidateQueries()
  }, [teamScope, projectScope, qc])

  const teamList = teams ?? []
  const showTeams = teamList.length > 1
  const projectList = (projects ?? []).filter(
    (p) => teamScope.team === '' || p.org_id === teamScope.team,
  )
  const selectable = (environments ?? []).filter((e) => e.kind !== 'preview')
  const showEnvs = enabled && selectable.length > 1
  const scoped = teamScope.team !== '' || projectScope !== '' || envScope !== ''
  if (!showTeams && projectList.length < 2 && !showEnvs && !scoped) return null

  const envChoices = environmentsFor(selectable, projectScope)
  const team = teamList.find((tm) => tm.id === teamScope.team)
  const project = projectList.find((p) => p.id === projectScope)
  const env = selectable.find((e) => e.id === envScope)
  const teamName = team?.default ? tTeams('page.defaultTeam') : team?.name
  const label = [teamName, project?.name ?? t('picker.allProjects'), env?.name]
    .filter(Boolean)
    .join(' / ')

  function changeOpen(next: boolean) {
    // The palette entry opens through the store; clear it on any change.
    setOrgSwitcherOpen(false)
    setOpen(next)
  }

  function applyTeam(id: string) {
    setTeamScope({ team: id, project: '' })
    void qc.invalidateQueries()
  }

  function pickTeam(id: string) {
    const owner = projects?.find((p) => p.id === projectScope)?.org_id
    if (id !== '' && projectScope !== '' && owner !== id) pickProject('')
    applyTeam(id)
  }

  function clearAll() {
    setProjectScope('')
    setEnvironmentScope('')
    if (teamScope.team !== '') applyTeam('')
  }

  function pickProject(id: string) {
    setProjectScope(id)
    if (!showEnvs) return
    const keep = environmentsFor(selectable, id).some((e) => e.id === envScope)
    if (!keep)
      setEnvironmentScope(
        id === '' ? '' : defaultEnvironmentFor(selectable, id),
      )
  }

  return (
    <div className="flex min-w-0 items-center gap-1">
      <Popover open={open || (wanted && showTeams)} onOpenChange={changeOpen}>
        <PopoverTrigger
          render={
            <Button
              variant="outline"
              size="sm"
              className="min-w-0 flex-1 justify-start @5xl:flex-none"
              aria-label={t('picker.aria')}
            />
          }
        >
          <FolderGlassIcon size="1.4em" aria-hidden="true" />
          <TruncatedText as="span" text={label} className="max-w-64 truncate" />
          <ChevronDownGlassIcon
            aria-hidden="true"
            className="ml-auto size-4.5"
          />
        </PopoverTrigger>
        <PopoverContent
          align="start"
          className={cn(
            'max-h-96 overflow-y-auto p-2',
            showTeams ? 'w-[min(48rem,90vw)]' : 'w-[min(32rem,90vw)]',
          )}
        >
          <div
            className={cn(
              'grid gap-2',
              showTeams && showEnvs && 'sm:grid-cols-3',
              showTeams !== showEnvs && 'sm:grid-cols-2',
            )}
          >
            {showTeams ? (
              <div className="min-w-0">
                <p className="flex items-center justify-between gap-2 px-2 pb-1 text-xs font-medium text-muted-foreground">
                  {tTeams('switcher.team')}
                  {team?.role ? <TeamRoleBadge role={team.role} /> : null}
                </p>
                <Suspense fallback={null}>
                  <OrgList
                    teams={teamList}
                    value={teamScope.team}
                    onChange={pickTeam}
                    onClose={() => {
                      changeOpen(false)
                    }}
                  />
                </Suspense>
              </div>
            ) : null}
            <div
              role="listbox"
              aria-label={t('picker.projects')}
              className="space-y-0.5"
            >
              <p className="px-2 pb-1 text-xs font-medium text-muted-foreground">
                {t('picker.projects')}
              </p>
              <Row
                active={projectScope === ''}
                onClick={() => {
                  pickProject('')
                }}
              >
                {t('picker.allProjects')}
              </Row>
              {projectList.map((p) => (
                <Row
                  key={p.id}
                  active={projectScope === p.id}
                  onClick={() => {
                    pickProject(p.id)
                  }}
                >
                  {p.name}
                </Row>
              ))}
            </div>
            {showEnvs ? (
              <div
                role="listbox"
                aria-label={t('picker.environments')}
                className="space-y-0.5"
              >
                <p className="px-2 pb-1 text-xs font-medium text-muted-foreground">
                  {t('picker.environments')}
                </p>
                <Row
                  active={envScope === ''}
                  onClick={() => {
                    setEnvironmentScope('')
                    setOpen(false)
                  }}
                >
                  {t('picker.allEnvironments')}
                </Row>
                {envChoices.map((e) => (
                  <Row
                    key={e.id}
                    active={envScope === e.id}
                    onClick={() => {
                      setEnvironmentScope(e.id)
                      setOpen(false)
                    }}
                  >
                    {e.name}
                  </Row>
                ))}
              </div>
            ) : null}
          </div>
        </PopoverContent>
      </Popover>
      {scoped ? (
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label={t('picker.clear')}
          title={t('picker.clear')}
          onClick={clearAll}
        >
          <XGlassIcon aria-hidden="true" className="size-4.5" />
        </Button>
      ) : null}
    </div>
  )
}
