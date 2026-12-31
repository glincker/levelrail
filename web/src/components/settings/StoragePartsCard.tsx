import { LoadError } from '@/components/LoadError'
import { lazy, Suspense } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { WrenchGlassIcon } from '@thesvg/ui-react'
import { FillBar, InfoTip } from '@/components/kit'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '@/hooks/useAbilities'
import { formatBytes } from '@/lib/format'
import { useCleanupOverview, useRunCleanup } from '../../queries/cleanup'
import { useApplyControlPlaneFix } from '../../queries/controlPlaneHealth'
import {
  dbSpaceKey,
  useCompactDB,
  useDBSpace,
  type DBSpacePart,
} from '../../queries/dbSpace'

const HistoryRulesCard = lazy(() => import('./HistoryRulesCard'))

// Sizes the control plane database by kind of history and prunes one kind at a time through
// the cleanup center, so each prune keeps its retention window, audit row and run history.
export function StoragePartsCard() {
  const { t } = useTranslation('storageParts')
  const qc = useQueryClient()
  const space = useDBSpace()
  const overview = useCleanupOverview()
  const run = useRunCleanup()
  const fix = useApplyControlPlaneFix()
  const compact = useCompactDB()
  const { can } = useAbilities()
  const result = compact.data
  const partLabel = (id: string) => {
    switch (id) {
      case 'deploys':
        return t('parts.deploys')
      case 'events':
        return t('parts.events')
      case 'audit':
        return t('parts.audit')
      default:
        return t('parts.metrics')
    }
  }
  const parts = space.data?.parts ?? []
  const busy = run.isPending || fix.isPending
  const largest = Math.max(1, ...parts.map((p) => p.bytes))

  const done = (part: DBSpacePart, rows: number) => {
    void qc.invalidateQueries({ queryKey: dbSpaceKey })
    toast.add({
      title:
        part.fix && !part.cleanup_targets?.length
          ? t('prunedMetrics')
          : t('pruned', { rows, part: partLabel(part.id) }),
      type: 'success',
    })
  }
  const failed = (e: Error) =>
    toast.add({
      title: t('pruneFailed'),
      description: e.message,
      type: 'error',
    })

  const prune = async (part: DBSpacePart) => {
    try {
      if (!part.cleanup_targets?.length && part.fix) {
        await fix.mutateAsync({ fix: part.fix as 'telemetry_prune' })
        done(part, 0)
        return
      }
      let rows = 0
      for (const id of part.cleanup_targets ?? []) {
        const target = overview.data?.targets.find((x) => x.id === id)
        if (!target) continue
        const res = await run.mutateAsync({ id, days: target.days })
        rows += res.rows
      }
      done(part, rows)
    } catch (e) {
      failed(e instanceof Error ? e : new Error(String(e)))
    }
  }

  const history = space.data?.history ?? []

  return (
    <>
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            {t('title')}
            <InfoTip compact>
              <p>{t('description')}</p>
              <p className="mt-2 font-mono">{t('cli')}</p>
            </InfoTip>
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-2">
          {space.isError && !space.data ? (
            <LoadError
              error={space.error}
              onRetry={() => void space.refetch()}
            />
          ) : space.isPending ? null : parts.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('empty')}</p>
          ) : (
            parts.map((p) => (
              <div
                key={p.id}
                className="flex flex-wrap items-center justify-between gap-3 text-sm"
              >
                <div className="min-w-0 flex-1 basis-48 space-y-1">
                  <p className="flex justify-between gap-2">
                    <span className="font-medium">{partLabel(p.id)}</span>
                    <span className="text-muted-foreground tabular-nums">
                      {formatBytes(p.bytes)}
                    </span>
                  </p>
                  <FillBar
                    value={(p.bytes / largest) * 100}
                    label={partLabel(p.id)}
                    tone="accent"
                  />
                </div>
                <Button
                  type="button"
                  size="sm"
                  disabled={busy || (!p.fix && !p.cleanup_targets?.length)}
                  onClick={() => {
                    void prune(p)
                  }}
                >
                  <WrenchGlassIcon size="1.4em" aria-hidden="true" />
                  {busy ? t('pruning') : t('prune')}
                </Button>
              </div>
            ))
          )}
          {can('root') ? (
            <div className="flex flex-wrap items-center gap-3 border-t pt-3 text-sm">
              <ConfirmAction
                title={t('compact.confirmTitle')}
                consequences={[t('compact.consequence')]}
                confirmLabel={t('compact.confirm')}
                pending={compact.isPending}
                error={compact.isError ? compact.error.message : null}
                onOpenChange={(open) => {
                  if (open) compact.reset()
                }}
                onConfirm={(close) => {
                  compact.mutate(undefined, { onSuccess: close })
                }}
                trigger={(open) => (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={open}
                  >
                    {t('compact.button')}
                  </Button>
                )}
              />
              {result ? (
                <p role="status">
                  {result.compacted
                    ? t('compact.done', {
                        before: formatBytes(result.bytes_before),
                        after: formatBytes(result.bytes_after),
                      })
                    : t('compact.skipped', { reason: result.reason })}
                </p>
              ) : null}
            </div>
          ) : null}
        </CardContent>
      </Card>
      {history.length > 0 && (
        <Suspense fallback={null}>
          <HistoryRulesCard history={history} />
        </Suspense>
      )}
    </>
  )
}
