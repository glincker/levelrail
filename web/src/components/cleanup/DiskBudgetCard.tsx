import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { useIsRoot } from '../../hooks/useIsRoot'
import { formatSize } from '../../lib/format'
import { scrollIfHashed } from '../../lib/paletteFields'
import { useDiskGC, type DiskGCCategory } from '../../queries/diskGC'

// Apply is offered only after a preview, and only while free space is under the budget.
export function DiskBudgetCard() {
  const { t } = useTranslation('cleanup')
  const isRoot = useIsRoot()
  const preview = useDiskGC()
  const apply = useDiskGC()
  if (!isRoot) return null

  const report = apply.data ?? preview.data
  const categories = report?.categories ?? []
  const underBudget =
    !!preview.data && preview.data.free_percent < preview.data.budget_percent
  const canApply =
    !apply.data && underBudget && (preview.data?.total_reclaim_bytes ?? 0) > 0

  const label = (c: DiskGCCategory) =>
    c.category === 'images'
      ? t('diskBudget.images')
      : c.category === 'build_cache'
        ? t('diskBudget.buildCache')
        : c.category

  return (
    <Card id="disk-budget" ref={scrollIfHashed}>
      <CardHeader>
        <CardTitle>{t('diskBudget.title')}</CardTitle>
        <CardDescription>{t('diskBudget.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        {report ? (
          <>
            <p>
              {t('diskBudget.budget', {
                free: report.free_percent.toFixed(1),
                budget: report.budget_percent,
              })}
            </p>
            <ul className="divide-y divide-border">
              {categories.map((c) => (
                <li key={c.category} className="py-1.5">
                  <p className="flex justify-between gap-3">
                    <span>
                      {label(c)} ({c.count})
                    </span>
                    <span className="tabular-nums">
                      {formatSize(
                        apply.data && !report.dry_run
                          ? c.reclaimed_bytes
                          : c.reclaim_bytes,
                      )}
                    </span>
                  </p>
                  {c.error ? (
                    <p role="alert" className="text-destructive">
                      {c.error}
                    </p>
                  ) : null}
                </li>
              ))}
            </ul>
          </>
        ) : null}
        {preview.data && !underBudget ? (
          <p className="text-muted-foreground">{t('diskBudget.notNeeded')}</p>
        ) : null}
        {apply.data ? (
          <p role="status">
            {apply.data.skipped
              ? t('diskBudget.skipped', { reason: apply.data.skipped })
              : t('diskBudget.done', {
                  size: formatSize(apply.data.total_reclaimed_bytes),
                })}
          </p>
        ) : null}
        {preview.isError ? (
          <p role="alert" className="text-destructive">
            {preview.error.message}
          </p>
        ) : null}
        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={preview.isPending || apply.isPending}
            onClick={() => {
              apply.reset()
              preview.mutate(false)
            }}
          >
            {preview.isPending
              ? t('diskBudget.checking')
              : t('diskBudget.preview')}
          </Button>
          {canApply ? (
            <ConfirmAction
              title={t('diskBudget.confirmTitle')}
              consequences={[t('diskBudget.consequence')]}
              confirmLabel={t('diskBudget.apply')}
              pending={apply.isPending}
              error={apply.isError ? apply.error.message : null}
              onConfirm={(close) => {
                apply.mutate(true, { onSuccess: close })
              }}
              trigger={(open) => (
                <Button type="button" size="sm" onClick={open}>
                  {t('diskBudget.apply')}
                </Button>
              )}
            />
          ) : null}
        </div>
      </CardContent>
    </Card>
  )
}

// ref: b032e7a9a13e
