import { useMemo, useState } from 'react'
import { Button } from '@/components/ui/button'
import { NativeSelect } from '@/components/ui/native-select'
import { RemovableChip } from '@/components/ui/removable-chip'
import { SearchSelect } from '@/components/ui/search-select'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { apiRequest } from '../../lib/apiRequest'
import { appKeys, useAppListOptional } from '../../queries/apps'
import { useDatabases } from '../../queries/databases'
import { useProjectListOptional } from '../../queries/projects'
import { useApiMutation } from '../../queries/useApiMutation'
import { ENABLE_IDLE_MINUTES } from './sleepPresets'
import { ClipReveal } from '@/components/ui/ClipReveal'

const toggle = (list: string[], name: string) =>
  list.includes(name) ? list.filter((n) => n !== name) : [...list, name]

/** SleepTargetPicker picks apps (sleep on only) and databases with search, chips and group filters. */
export function SleepTargetPicker({
  apps,
  databases,
  onApps,
  onDatabases,
}: {
  apps: string[]
  databases: string[]
  onApps: (names: string[]) => void
  onDatabases: (names: string[]) => void
}) {
  const t = useUntypedNamespaceT('sleepSchedules')
  const [filter, setFilter] = useState<'project' | 'tag' | null>(null)
  const appList = useAppListOptional()
  const dbList = useDatabases()
  const projects = useProjectListOptional()
  const enable = useApiMutation({
    fn: async (names: string[]) => {
      for (const name of names) {
        await apiRequest(`/api/v1/apps/${encodeURIComponent(name)}/sleep`, {
          method: 'PUT',
          body: { idle_minutes: ENABLE_IDLE_MINUTES },
          fallbackMessage: t('enableFailed'),
        })
      }
    },
    invalidate: [appKeys.all],
  })

  const all = useMemo(() => appList.data ?? [], [appList.data])
  const eligible = all.filter((a) => a.sleep)
  const off = all.filter((a) => !a.sleep).map((a) => a.name)
  const projectName = (id: string) =>
    (projects.data ?? []).find((p) => p.id === id)?.name ?? id
  const groups = useMemo(() => {
    const byProject = new Map<string, string[]>()
    const byTag = new Map<string, string[]>()
    for (const a of all.filter((x) => x.sleep)) {
      if (a.project_id) {
        byProject.set(a.project_id, [
          ...(byProject.get(a.project_id) ?? []),
          a.name,
        ])
      }
      for (const tag of a.tags ?? []) {
        byTag.set(tag, [...(byTag.get(tag) ?? []), a.name])
      }
    }
    return { project: byProject, tag: byTag }
  }, [all])

  const addApps = (names: string[]) => {
    onApps([...new Set([...apps, ...names])])
  }
  const options = [
    ...eligible.map((a) => ({
      value: `app:${a.name}`,
      label: a.name,
      group: 'apps',
    })),
    ...(dbList.data ?? []).map((d) => ({
      value: `db:${d.name}`,
      label: d.name,
      group: 'databases',
    })),
  ]
  const chipBtn = 'h-7 px-2 text-xs'
  const filterOptions = filter ? [...groups[filter].entries()] : []
  return (
    <fieldset className="space-y-2">
      <legend className="text-xs text-muted-foreground">
        {t('targets.legend')}
      </legend>
      <div className="flex flex-wrap items-center gap-2">
        <SearchSelect
          options={options}
          value=""
          onValueChange={(v) => {
            if (v.startsWith('app:')) onApps(toggle(apps, v.slice(4)))
            else onDatabases(toggle(databases, v.slice(3)))
          }}
          groupLabels={{ apps: t('form.apps'), databases: t('form.databases') }}
          ariaLabel={t('targets.search')}
          searchPlaceholder={t('targets.search')}
          emptyMessage={t('targets.empty')}
          className="h-8 w-56"
        />
        <Button
          type="button"
          size="sm"
          variant="outline"
          className={chipBtn}
          disabled={eligible.length === 0}
          onClick={() => {
            addApps(eligible.map((a) => a.name))
          }}
        >
          {t('targets.all')}
        </Button>
        {(['project', 'tag'] as const).map((kind) =>
          groups[kind].size > 0 ? (
            <Button
              key={kind}
              type="button"
              size="sm"
              variant={filter === kind ? 'secondary' : 'outline'}
              className={chipBtn}
              aria-pressed={filter === kind}
              onClick={() => {
                setFilter(filter === kind ? null : kind)
              }}
            >
              {t(`targets.by_${kind}`)}
            </Button>
          ) : null,
        )}
        {filter ? (
          <NativeSelect
            aria-label={t(`targets.by_${filter}`)}
            value=""
            className="h-8 w-40"
            onChange={(e) => {
              addApps(groups[filter].get(e.target.value) ?? [])
            }}
          >
            <option value="">{t('targets.choose')}</option>
            {filterOptions.map(([key, names]) => (
              <option key={key} value={key}>
                {filter === 'project' ? projectName(key) : key} ({names.length})
              </option>
            ))}
          </NativeSelect>
        ) : null}
      </div>
      {apps.length + databases.length > 0 ? (
        <div className="flex flex-wrap gap-1.5">
          {apps.map((n) => (
            <RemovableChip
              key={`a-${n}`}
              label={n}
              onRemove={() => {
                onApps(apps.filter((x) => x !== n))
              }}
            />
          ))}
          {databases.map((n) => (
            <RemovableChip
              key={`d-${n}`}
              label={n}
              onRemove={() => {
                onDatabases(databases.filter((x) => x !== n))
              }}
            />
          ))}
        </div>
      ) : null}
      {off.length > 0 ? (
        <p className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          <span className="min-w-0 truncate">
            <ClipReveal text={off.join(', ')} />
            {t('targets.off', { count: off.length })}
          </span>
          <Button
            type="button"
            size="sm"
            variant="outline"
            className={chipBtn}
            disabled={enable.isPending}
            onClick={() => {
              enable.mutate(off)
            }}
          >
            {t('targets.enable')}
          </Button>
        </p>
      ) : null}
      {enable.error ? (
        <p role="alert" className="text-sm text-destructive">
          {enable.error.message}
        </p>
      ) : null}
    </fieldset>
  )
}

// ref: 6052cb045d89
