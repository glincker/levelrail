import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { formatSize } from '../../lib/format'
import {
  CATEGORY_STYLE,
  groupTargets,
  isReadThrough,
  percentOf,
  type CategorySlice,
} from '../../lib/cleanup'
import {
  modeBadgeOf,
  reclaimableBytes,
  type ModeBadge,
} from '../../lib/cleanupDisk'
import { usePreviewCleanup, useRunCleanup } from '../../queries/cleanup'
import type { CleanupTarget } from '../../types/cleanup'
import { UsageBar } from './UsageBar'

const BADGE_VARIANT: Record<ModeBadge, 'success' | 'warning' | 'outline'> = {
  auto: 'success',
  preview: 'warning',
  manual: 'outline',
}

function runnable(targets: CleanupTarget[]): CleanupTarget[] {
  return targets.filter((x) => isReadThrough(x) || x.days > 0)
}

function CategoryRow({
  slice,
  total,
  canEdit,
}: {
  slice: CategorySlice
  total: number
  canEdit: boolean
}) {
  const { t } = useTranslation('cleanup')
  const preview = usePreviewCleanup()
  const run = useRunCleanup()
  const [impact, setImpact] = useState<{ rows: number; bytes: number } | null>(
    null,
  )
  const [confirm, setConfirm] = useState(false)
  const list = runnable(slice.targets)
  const reclaim = reclaimableBytes(slice.targets)
  const badge = modeBadgeOf(slice.targets)
  const style = CATEGORY_STYLE[slice.category]

  async function measure(): Promise<{ rows: number; bytes: number } | null> {
    const sum = { rows: 0, bytes: 0 }
    try {
      for (const x of list) {
        const r = await preview.mutateAsync({ id: x.id, days: x.days })
        sum.rows += r.rows
        sum.bytes += r.bytes
      }
    } catch (err) {
      toast.add({
        type: 'error',
        title: t('disk.breakdown.previewError', {
          message: err instanceof Error ? err.message : String(err),
        }),
      })
      return null
    }
    setImpact(sum)
    return sum
  }

  async function clean() {
    setConfirm(false)
    let freed = 0
    try {
      for (const x of list) {
        const r = await run.mutateAsync({ id: x.id, days: x.days })
        if (r.error) throw new Error(r.error)
        freed += r.bytes
      }
      setImpact(null)
      toast.add({
        type: 'success',
        title: t('disk.breakdown.cleaned', { size: formatSize(freed) }),
      })
    } catch (err) {
      toast.add({
        type: 'error',
        title: t('disk.breakdown.cleanError', {
          message: err instanceof Error ? err.message : String(err),
        }),
      })
    }
  }

  const busy = preview.isPending || run.isPending
  return (
    <li className="space-y-2 px-3 py-3 sm:px-4">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <div className="min-w-0 flex-1">
          <p className="flex flex-wrap items-center gap-2 text-sm font-medium text-foreground">
            {t(`categories.${slice.category}`)}
            <Badge variant={BADGE_VARIANT[badge]}>
              {t(`disk.breakdown.mode.${badge}`)}
            </Badge>
          </p>
          <p className="text-xs text-muted-foreground tabular-nums">
            {reclaim !== null
              ? t('disk.breakdown.reclaimable', { size: formatSize(reclaim) })
              : t('disk.breakdown.stored', { size: formatSize(slice.bytes) })}
            {impact
              ? ` · ${t('disk.breakdown.wouldFree', {
                  size: formatSize(impact.bytes),
                  count: impact.rows,
                })}`
              : ''}
          </p>
        </div>
        <div className="flex gap-2">
          <Button
            size="sm"
            variant="outline"
            disabled={!canEdit || busy || list.length === 0}
            onClick={() => {
              void measure()
            }}
          >
            {t('disk.breakdown.preview')}
          </Button>
          <Button
            size="sm"
            variant="destructive"
            disabled={!canEdit || busy || list.length === 0}
            onClick={() => {
              void (async () => {
                if (await measure()) setConfirm(true)
              })()
            }}
          >
            {t('disk.breakdown.clean')}
          </Button>
        </div>
      </div>
      <UsageBar
        className="h-1.5"
        label={t('hero.segmentLabel', {
          category: t(`categories.${slice.category}`),
          size: formatSize(slice.bytes),
          percent: Math.round(percentOf(slice.bytes, total)),
        })}
        segments={[
          {
            key: slice.category,
            percent: percentOf(slice.bytes, total),
            tone: style.tone,
            faded: style.faded,
          },
        ]}
      />
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title={t('disk.breakdown.confirmTitle', {
          category: t(`categories.${slice.category}`),
        })}
        description={t('disk.breakdown.confirmBody', {
          size: formatSize(impact?.bytes ?? 0),
          count: impact?.rows ?? 0,
        })}
        consequences={[t('confirmRun.consequence')]}
        confirmLabel={t('disk.breakdown.clean')}
        cancelLabel={t('confirmRun.cancel')}
        tone="destructive"
        onConfirm={() => {
          void clean()
        }}
      />
    </li>
  )
}

/** One row per category: reclaimable bytes, mode badge, and Preview and Clean now. */
export function CleanupCategoryBreakdown({
  targets,
  canEdit,
}: {
  targets: CleanupTarget[]
  canEdit: boolean
}) {
  const { t } = useTranslation('cleanup')
  const groups = groupTargets(targets)
  const total = groups.reduce((sum, g) => sum + g.bytes, 0)
  return (
    <section
      aria-label={t('disk.breakdown.title')}
      className="rounded-lg border border-border bg-card"
    >
      <h2 className="border-b border-border px-3 py-2 text-sm font-medium sm:px-4">
        {t('disk.breakdown.title')}
      </h2>
      <ul className="divide-y divide-border">
        {groups.map((g) => (
          <CategoryRow
            key={g.category}
            slice={g}
            total={total}
            canEdit={canEdit}
          />
        ))}
      </ul>
    </section>
  )
}

// ref: 8fa006b5a6c9
