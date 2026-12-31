import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ApiError, readErrorMessage } from '../../lib/apiError'
import { discoverAppHealth } from '../../queries/healthDiscovery'
import { useHealthPresets } from '../../queries/healthPresets'
import type { ServiceHealth } from '../../types/appDetail'

// Each probe tries every candidate path, so only a few apps are probed at once.
const PARALLEL = 3
const NS_PER_SECOND = 1_000_000_000

interface PlanRow {
  app: string
  shown: ServiceHealth | null
  paths: string[]
  error?: string
}

type Outcome = { state: 'saved' | 'changed' } | { state: 'error'; text: string }

interface HealthRead {
  health: ServiceHealth | null
  revision?: string
}

async function healthRequest(
  app: string,
  body?: ServiceHealth,
  revision?: string,
): Promise<HealthRead> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(app)}/health`,
    body && {
      method: 'PUT',
      headers: {
        'Content-Type': 'application/json',
        ...(revision && { 'If-Match': `"${revision}"` }),
      },
      body: JSON.stringify(body),
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `health failed: ${String(res.status)}`),
    )
  }
  return (await res.json()) as HealthRead
}

async function planRow(app: string): Promise<PlanRow> {
  try {
    const { health: shown } = await healthRequest(app)
    const found = await discoverAppHealth(app)
    const paths = found.attempts.filter((a) => a.success).map((a) => a.path)
    return { app, shown, paths }
  } catch (err) {
    return { app, shown: null, paths: [], error: (err as Error).message }
  }
}

async function planAll(apps: string[]): Promise<PlanRow[]> {
  const rows: PlanRow[] = []
  const queue = apps.entries()
  // The workers share one iterator, so each app is probed once.
  const worker = async () => {
    for (const [i, app] of queue) rows[i] = await planRow(app)
  }
  await Promise.all(Array.from({ length: PARALLEL }, worker))
  return rows
}

export function BulkHealthDialog({
  apps,
  onClose,
}: Readonly<{ apps: string[]; onClose: () => void }>) {
  const { t } = useTranslation('fleetAudit')
  const queryClient = useQueryClient()
  const timing = useHealthPresets()?.readiness
  const [targets] = useState(apps)
  const [unticked, setUnticked] = useState<ReadonlySet<string>>(new Set())
  const [outcomes, setOutcomes] = useState<Record<string, Outcome>>({})
  const plan = useQuery({
    queryKey: ['bulk-health', targets],
    queryFn: () => planAll(targets),
    retry: false,
    gcTime: 0,
    staleTime: Infinity,
  })
  const selected = (plan.data ?? []).filter(
    (r) =>
      r.paths.length > 0 &&
      !unticked.has(r.app) &&
      outcomes[r.app]?.state !== 'saved',
  )

  const apply = useMutation({
    mutationFn: async (rows: PlanRow[]) => {
      for (const row of rows) {
        let outcome: Outcome
        const [path] = row.paths
        if (!path) continue
        try {
          const { health: now, revision } = await healthRequest(row.app)
          // Write only over the config this list was built from.
          if (
            now?.readiness ||
            now?.liveness ||
            JSON.stringify(now) !== JSON.stringify(row.shown)
          ) {
            outcome = { state: 'changed' }
          } else {
            const next = {
              ...now,
              readiness: {
                path,
                ...(timing && {
                  interval: timing.interval_seconds * NS_PER_SECOND,
                  timeout: timing.timeout_seconds * NS_PER_SECOND,
                }),
              },
            }
            await healthRequest(row.app, next, revision)
            outcome = { state: 'saved' }
          }
        } catch (err) {
          outcome =
            err instanceof ApiError && err.code === 'health_changed'
              ? { state: 'changed' }
              : { state: 'error', text: (err as Error).message }
        }
        setOutcomes((prev) => ({ ...prev, [row.app]: outcome }))
      }
    },
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: ['fleet-audit'] }),
  })

  const toggle = (app: string, on: boolean) => {
    const next = new Set(unticked)
    if (on) next.delete(app)
    else next.add(app)
    setUnticked(next)
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      title={t('bulk.open')}
      subtitle={t('bulk.reason')}
    >
      {plan.data ? (
        <Table density="compact">
          <TableHeader>
            <TableRow>
              <TableHead>{t('bulk.app')}</TableHead>
              <TableHead>{t('bulk.now')}</TableHead>
              <TableHead>{t('bulk.next')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {plan.data.map((r) => {
              const outcome = outcomes[r.app]
              const path = r.paths[0]
              return (
                <TableRow key={r.app}>
                  <TableCell className="font-medium">{r.app}</TableCell>
                  <TableCell className="text-muted-foreground">
                    {r.shown?.startup ? t('bulk.startupOnly') : t('bulk.none')}
                  </TableCell>
                  <TableCell>
                    {path ? (
                      <label className="flex items-center gap-2">
                        <Checkbox
                          checked={!unticked.has(r.app)}
                          disabled={apply.isPending}
                          onCheckedChange={(on) => toggle(r.app, on)}
                          aria-label={t('bulk.tick', { path, app: r.app })}
                        />
                        <span className="font-mono">GET {path}</span>
                      </label>
                    ) : (
                      <span className="text-muted-foreground">
                        {r.error ?? t('bulk.noPath')}
                      </span>
                    )}
                    {r.paths.length > 1 ? (
                      <p className="text-xs text-muted-foreground">
                        {t('bulk.also', { paths: r.paths.slice(1).join(', ') })}
                      </p>
                    ) : null}
                    {outcome ? (
                      <p role="status" className="text-xs">
                        {outcome.state === 'error'
                          ? outcome.text
                          : t(`bulk.${outcome.state}`)}
                      </p>
                    ) : null}
                  </TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
      ) : plan.isError ? (
        <LoadError error={plan.error} onRetry={() => void plan.refetch()} />
      ) : (
        <div className="space-y-2" role="status">
          <p className="text-muted-foreground">{t('bulk.probing')}</p>
          <Skeleton className="h-24 w-full" />
        </div>
      )}
      <ModalFooter status={t('bulk.effect')}>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('bulk.cancel')}
        </Button>
        <Button
          type="button"
          disabled={selected.length === 0 || apply.isPending}
          onClick={() => apply.mutate(selected)}
        >
          {t('bulk.apply', { n: selected.length })}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 2c9592450807
