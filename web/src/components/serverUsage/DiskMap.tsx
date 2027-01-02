import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { formatSize } from '../../lib/format'
import {
  useDiskMap,
  useDiskReclaim,
  type DiskReclaim,
} from '../../queries/serverUsage'
import { SWATCH } from './swatch'
import { ClipReveal } from '@/components/ui/ClipReveal'

// Block width steps by share of the total, so the biggest user reads first.
function basisFor(share: number): string {
  if (share >= 0.5) return 'basis-full'
  if (share >= 0.25) return 'basis-1/2'
  if (share >= 0.1) return 'basis-1/3'
  return 'basis-1/4'
}

interface Pending {
  name: string
  size: number
  request: DiskReclaim
}

export function DiskMap() {
  const { t } = useTranslation('nodes')
  const { data, isPending, isError } = useDiskMap()
  const reclaim = useDiskReclaim()
  const [pending, setPending] = useState<Pending | null>(null)

  if (isError) return null
  const apps = data?.apps ?? []
  const cache = data?.build_cache_bytes ?? 0
  const total = apps.reduce((sum, a) => sum + a.total_bytes, 0) + cache

  const run = async (p: Pending) => {
    try {
      await reclaim.mutateAsync(p.request)
      toast.add({
        title: t('diskMap.done', { name: p.name }),
        type: 'success',
      })
    } catch {
      // The mutation cache already shows the error.
    }
  }

  const reclaimButton = (p: Pending, label: string) => (
    <Button
      size="sm"
      variant="outline"
      disabled={reclaim.isPending}
      onClick={() => setPending(p)}
    >
      {label}
    </Button>
  )

  return (
    <Card className="rounded-xl">
      <CardHeader>
        <CardTitle>{t('diskMap.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        {isPending ? (
          <Skeleton className="h-48 w-full" />
        ) : total === 0 ? (
          <p className="text-sm text-muted-foreground">{t('diskMap.empty')}</p>
        ) : (
          <ul className="flex flex-wrap gap-2">
            {apps.map((a, i) => (
              <li
                key={a.app}
                className={`min-w-44 grow overflow-hidden rounded-xl border border-border bg-muted/30 ${basisFor(a.total_bytes / total)}`}
              >
                <div
                  aria-hidden="true"
                  className={`h-1.5 ${SWATCH[i % SWATCH.length]}`}
                />
                <div className="space-y-2 p-3">
                  <div className="flex items-baseline justify-between gap-2">
                    <Link
                      to="/apps/$name"
                      params={{ name: a.app }}
                      className="min-w-0 truncate text-sm font-medium hover:underline"
                    >
                      <ClipReveal text={a.app} />
                      {a.app}
                    </Link>
                    <span className="shrink-0 text-sm font-semibold whitespace-nowrap tabular-nums">
                      {formatSize(a.total_bytes)}
                    </span>
                  </div>
                  <p className="text-xs text-muted-foreground">
                    {t('diskMap.split', {
                      images: formatSize(a.image_bytes),
                      volumes: formatSize(a.volume_bytes),
                      logs: formatSize(a.log_bytes),
                    })}
                  </p>
                  <div className="flex flex-wrap gap-2">
                    {a.reclaim_image_ids.length > 0 &&
                      reclaimButton(
                        {
                          name: a.app,
                          size: a.reclaim_image_bytes,
                          request: {
                            kind: 'images',
                            ids: a.reclaim_image_ids,
                          },
                        },
                        t('diskMap.reclaimImages', {
                          size: formatSize(a.reclaim_image_bytes),
                        }),
                      )}
                    {a.logs_over_budget &&
                      reclaimButton(
                        {
                          name: a.app,
                          size: a.log_bytes,
                          request: { kind: 'logs', app: a.app },
                        },
                        t('diskMap.trimLogs'),
                      )}
                  </div>
                </div>
              </li>
            ))}
            {cache > 0 && (
              <li
                className={`min-w-44 grow overflow-hidden rounded-xl border border-dashed border-border ${basisFor(cache / total)}`}
              >
                <div
                  aria-hidden="true"
                  className="h-1.5 bg-[var(--chart-muted)]"
                />
                <div className="space-y-2 p-3">
                  <div className="flex items-baseline justify-between gap-2">
                    <span className="text-sm font-medium">
                      {t('diskMap.buildCache')}
                    </span>
                    <span className="shrink-0 text-sm font-semibold whitespace-nowrap tabular-nums">
                      {formatSize(cache)}
                    </span>
                  </div>
                  {(data?.build_cache_reclaimable_bytes ?? 0) > 0 &&
                    reclaimButton(
                      {
                        name: t('diskMap.buildCache'),
                        size: data?.build_cache_reclaimable_bytes ?? 0,
                        request: { kind: 'build_cache' },
                      },
                      t('diskMap.reclaim'),
                    )}
                </div>
              </li>
            )}
          </ul>
        )}
        {(data?.unavailable.length ?? 0) > 0 && (
          <p className="text-xs text-muted-foreground">
            {t('diskMap.partial', {
              parts: data?.unavailable
                .map((part) => t(`diskMap.parts.${part}`))
                .join(', '),
            })}
          </p>
        )}
        <Button
          size="sm"
          variant="ghost"
          render={<Link to="/storage" />}
          nativeButton={false}
        >
          {t('diskMap.volumesLink')}
        </Button>
      </CardContent>
      <ConfirmDialog
        open={pending !== null}
        onOpenChange={(open) => {
          if (!open) setPending(null)
        }}
        title={t('diskMap.confirmTitle', { name: pending?.name ?? '' })}
        description={t(`diskMap.confirm.${pending?.request.kind ?? 'images'}`, {
          size: formatSize(pending?.size ?? 0),
        })}
        confirmLabel={t('diskMap.reclaim')}
        cancelLabel={t('diskMap.cancel')}
        tone="destructive"
        onConfirm={() => {
          if (pending) void run(pending)
          setPending(null)
        }}
      />
    </Card>
  )
}

// ref: 1dd25c8aa3b1
