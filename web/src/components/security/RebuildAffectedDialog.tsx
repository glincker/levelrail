import { useState } from 'react'
import { useQueries, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { useCanDeploy } from '@/hooks/useCanDeploy'
import { apiRequest } from '@/lib/apiRequest'
import { appKeys } from '@/queries/apps'
import type { BaseImageStatus } from '@/queries/baseImage'

type Outcome = { deployId: string } | { error: string }

const basePath = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/base-image`

function RebuildList({
  apps,
  onClose,
}: {
  apps: string[]
  onClose: () => void
}) {
  const { t } = useTranslation('packageSearch')
  const queryClient = useQueryClient()
  const canDeploy = useCanDeploy()
  const [outcomes, setOutcomes] = useState<Record<string, Outcome>>({})
  const [running, setRunning] = useState(false)
  const states = useQueries({
    queries: apps.map((app) => ({
      queryKey: [...appKeys.detail(app), 'base-image'] as const,
      queryFn: ({ signal }: { signal: AbortSignal }) =>
        apiRequest<BaseImageStatus>(basePath(app), {
          fallbackMessage: 'base image status failed',
          signal,
        }),
      retry: false,
    })),
  })
  const ready = apps.filter(
    (app, i) => states[i]?.data?.rebuild.available && !(app in outcomes),
  )

  // One at a time, so a small server is not asked to build everything at once.
  async function rebuildAll() {
    setRunning(true)
    for (const app of ready) {
      let outcome: Outcome
      try {
        const queued = await apiRequest<{ deploy_id: string }>(
          `${basePath(app)}/rebuild`,
          { method: 'POST', fallbackMessage: 'rebuild failed' },
        )
        outcome = { deployId: queued.deploy_id }
      } catch (err) {
        outcome = { error: err instanceof Error ? err.message : String(err) }
      }
      setOutcomes((prev) => ({ ...prev, [app]: outcome }))
      void queryClient.invalidateQueries({ queryKey: appKeys.detail(app) })
    }
    setRunning(false)
  }

  function status(app: string, i: number) {
    const outcome = outcomes[app]
    if (outcome) {
      return 'error' in outcome ? (
        <span className="text-destructive">{outcome.error}</span>
      ) : (
        <Link
          to="/apps/$name"
          params={{ name: app }}
          className="underline"
          onClick={onClose}
        >
          {t('rebuild.queued')}
        </Link>
      )
    }
    const state = states[i]
    if (state?.isError) {
      return <span className="text-destructive">{state.error.message}</span>
    }
    if (!state?.data) return t('rebuild.checking')
    const { available, reason } = state.data.rebuild
    if (available) return t('rebuild.ready')
    return t(`rebuild.reasons.${reason ?? 'no_update'}`)
  }

  return (
    <div className="space-y-4 text-sm">
      <ul className="divide-y divide-border" aria-live="polite">
        {apps.map((app, i) => (
          <li key={app} className="flex flex-wrap justify-between gap-2 py-2">
            <span className="font-medium break-all">{app}</span>
            <span className="text-muted-foreground">{status(app, i)}</span>
          </li>
        ))}
      </ul>
      <p className="text-muted-foreground">{t('rebuild.after')}</p>
      <ModalFooter>
        <Button
          type="button"
          disabled={!canDeploy || running || ready.length === 0}
          onClick={() => void rebuildAll()}
        >
          {running
            ? t('rebuild.running')
            : t('rebuild.confirm', { total: ready.length })}
        </Button>
      </ModalFooter>
    </div>
  )
}

// RebuildAffectedDialog rebuilds the apps a package search found, on fresh base images.
export function RebuildAffectedDialog({ apps }: { apps: string[] }) {
  const { t } = useTranslation('packageSearch')
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button type="button" variant="outline" onClick={() => setOpen(true)}>
        {t('rebuild.open', { total: apps.length })}
      </Button>
      {open ? (
        <ModalShell
          open
          onOpenChange={setOpen}
          size="md"
          title={t('rebuild.title')}
          subtitle={t('rebuild.subtitle')}
        >
          <RebuildList apps={apps} onClose={() => setOpen(false)} />
        </ModalShell>
      ) : null}
    </>
  )
}

// ref: d5b9a30c92bb
