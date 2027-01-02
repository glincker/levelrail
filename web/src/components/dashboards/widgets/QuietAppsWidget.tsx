import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { MoonGlassIcon, UndoGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatSize } from '@/lib/format'
import { formatDateTime } from '@/lib/formatDate'
import { useAppResourceUsage } from '@/queries/appResourceUsage'
import { appKeys } from '@/queries/apps'
import { useQuietApps } from '@/queries/quietApps'
import { applySleepBulk, type SleepAction } from '@/queries/sleepBulk'
import { sleepFleetKey } from '@/queries/sleepFleet'
import { Muted, WidgetSkeleton } from './parts'

/** Apps with no deploy and no traffic lately; unknown traffic is labelled, never called quiet. */
export function QuietAppsWidget() {
  const { t } = useTranslation('dashboards')
  const q = useQuietApps()
  const usage = useAppResourceUsage()
  const queryClient = useQueryClient()
  const [selected, setSelected] = useState<string[]>([])
  const run = useMutation({
    mutationFn: (req: { action: SleepAction; apps: string[] }) =>
      applySleepBulk(req),
    onSuccess: () => {
      setSelected([])
      for (const queryKey of [appKeys.all, sleepFleetKey, ['apps-quiet']]) {
        void queryClient.invalidateQueries({ queryKey })
      }
    },
  })
  if (q.isLoading) return <WidgetSkeleton />
  if (q.error || !q.data) return <Muted>{t('fleet.loadFailed')}</Muted>
  const { apps, days } = q.data
  if (apps.length === 0) {
    return <Muted>{t('fleet.quiet.empty', { count: days })}</Muted>
  }
  // Unknown traffic is never offered for sleep.
  const quiet = apps.filter((a) => a.status === 'quiet').map((a) => a.name)
  const picked = quiet.filter((name) => selected.includes(name))
  const memory = (usage.data ?? [])
    .filter((u) => picked.includes(u.name))
    .reduce((sum, u) => sum + (u.memory_usage_bytes ?? 0), 0)
  const items = run.data?.items ?? []
  const done = items.filter((i) => i.status === 'done').map((i) => i.name)
  const notDone = items.filter((i) => i.status !== 'done')
  return (
    <div className="space-y-2">
      <ul className="max-h-48 space-y-1 overflow-y-auto p-1 text-sm">
        {apps.map((a) => (
          <li key={a.name} className="flex items-center gap-2">
            {a.status === 'quiet' ? (
              <Checkbox
                aria-label={t('fleet.quiet.select', { name: a.name })}
                checked={selected.includes(a.name)}
                onCheckedChange={(on) =>
                  setSelected((prev) =>
                    on ? [...prev, a.name] : prev.filter((n) => n !== a.name),
                  )
                }
              />
            ) : (
              <span aria-hidden="true" className="size-4 shrink-0" />
            )}
            <Link
              to="/apps/$name/overview"
              params={{ name: a.name }}
              className="flex min-w-0 flex-1 justify-between gap-3 rounded-sm hover:underline focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none"
            >
              <TruncatedText as="span" text={a.name} />
              <span className="shrink-0 text-xs text-muted-foreground">
                {a.status === 'unknown'
                  ? t('fleet.quiet.unknown')
                  : a.last_deploy_at
                    ? formatDateTime(new Date(a.last_deploy_at), {
                        dateStyle: 'medium',
                      })
                    : t('fleet.quiet.never')}
              </span>
            </Link>
          </li>
        ))}
      </ul>
      {quiet.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2">
          <Button
            size="sm"
            variant="ghost"
            onClick={() =>
              setSelected(picked.length === quiet.length ? [] : quiet)
            }
          >
            {picked.length === quiet.length
              ? t('fleet.quiet.clear')
              : t('fleet.quiet.selectAll')}
          </Button>
          <Button
            size="sm"
            disabled={picked.length === 0 || run.isPending}
            onClick={() => run.mutate({ action: 'sleep', apps: picked })}
          >
            <MoonGlassIcon aria-hidden="true" className="size-4" />
            {t('fleet.quiet.sleep', { count: picked.length })}
          </Button>
          {memory > 0 ? (
            <span className="text-xs text-muted-foreground tabular-nums">
              {t('fleet.quiet.frees', { size: formatSize(memory) })}
            </span>
          ) : null}
        </div>
      ) : null}
      <div role="status" className="space-y-1 text-xs empty:hidden">
        {run.error ? (
          <p className="text-destructive">{run.error.message}</p>
        ) : null}
        {done.length > 0 ? (
          <p className="flex flex-wrap items-center gap-2">
            {run.variables?.action === 'wake'
              ? t('fleet.quiet.woke', { count: done.length })
              : t('fleet.quiet.slept', { count: done.length })}
            {run.variables?.action === 'sleep' ? (
              <Button
                size="sm"
                variant="outline"
                disabled={run.isPending}
                onClick={() => run.mutate({ action: 'wake', apps: done })}
              >
                <UndoGlassIcon aria-hidden="true" className="size-4" />
                {t('fleet.quiet.undo')}
              </Button>
            ) : null}
          </p>
        ) : null}
        {notDone.map((i) => (
          <p key={i.name} className="text-tone-warning">
            {i.name}: {i.reasons.map((r) => r.detail).join(', ') || i.status}
          </p>
        ))}
      </div>
    </div>
  )
}
