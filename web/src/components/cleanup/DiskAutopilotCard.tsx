import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { formatDateTime } from '@/lib/formatDate'
import { useIsRoot } from '../../hooks/useIsRoot'
import { ApiError } from '../../lib/apiError'
import { formatSize } from '../../lib/format'
import { scrollIfHashed } from '../../lib/paletteFields'
import {
  useDiskAutopilot,
  useRunDiskAutopilot,
  useSetDiskAutopilot,
} from '../../queries/diskAutopilot'
import { LoadError } from '../LoadError'

export function DiskAutopilotCard() {
  const { t } = useTranslation('janitor')
  const isRoot = useIsRoot()
  const status = useDiskAutopilot()
  const toggle = useSetDiskAutopilot()
  const preview = useRunDiskAutopilot(true)
  const run = useRunDiskAutopilot(false)
  const [confirming, setConfirming] = useState(false)

  if (status.error instanceof ApiError && status.error.status === 403) {
    return null
  }
  const data = status.data
  const planned = preview.data?.planned ?? []
  const items = planned.map((c) =>
    t('autopilot.planned', {
      kind: t(`stage.${c.kind}`, { defaultValue: c.kind }),
      count: c.count,
      size: formatSize(c.bytes),
    }),
  )
  const enabled = data?.settings.enabled ?? false

  return (
    <Card id="disk-autopilot" ref={scrollIfHashed}>
      <CardHeader>
        <CardTitle>{t('autopilot.title')}</CardTitle>
        <CardDescription>{t('autopilot.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {status.isPending ? <Skeleton className="h-24 w-full" /> : null}
        {status.error ? (
          <LoadError
            title={t('autopilot.loadError')}
            error={status.error}
            onRetry={() => void status.refetch()}
          />
        ) : null}
        {data ? (
          <>
            <label className="flex items-center gap-2 text-sm">
              <Switch
                checked={enabled}
                disabled={!isRoot || toggle.isPending}
                onCheckedChange={(next) => {
                  preview.reset()
                  toggle.mutate(next, {
                    onError: (e) =>
                      toast.add({ title: e.message, type: 'error' }),
                  })
                }}
              />
              {t(enabled ? 'autopilot.on' : 'autopilot.off')}
            </label>
            <p className="text-sm text-muted-foreground">
              {data.free_percent >= 0
                ? t('autopilot.free', {
                    percent: data.free_percent.toFixed(1),
                    threshold: data.settings.threshold_free_percent,
                  })
                : t('status.freeUnknown')}
            </p>
            <p className="text-sm text-muted-foreground">
              {data.last_run
                ? t('autopilot.lastRun', {
                    when: formatDateTime(new Date(data.last_run)),
                    size: formatSize(data.last_reclaimed_bytes),
                  })
                : t('autopilot.neverRan')}
            </p>
            {isRoot ? (
              <div className="flex flex-wrap items-center gap-2">
                <Button
                  size="sm"
                  variant="outline"
                  loading={preview.isPending}
                  onClick={() => {
                    run.reset()
                    preview.mutate()
                  }}
                >
                  {t('actions.preview')}
                </Button>
                <Button
                  size="sm"
                  disabled={!enabled || items.length === 0 || run.isPending}
                  onClick={() => setConfirming(true)}
                >
                  {t('actions.runNow')}
                </Button>
                <span className="text-xs text-muted-foreground">
                  {t(enabled ? 'autopilot.previewFirst' : 'autopilot.runOff')}
                </span>
              </div>
            ) : null}
            {preview.data ? (
              <div role="status" className="text-sm">
                {items.length === 0 ? (
                  <p>{t('report.empty')}</p>
                ) : (
                  <ul className="list-disc pl-5">
                    {items.map((line) => (
                      <li key={line}>{line}</li>
                    ))}
                  </ul>
                )}
              </div>
            ) : null}
            {run.data ? (
              <p role="status" className="text-sm">
                {run.data.outcome === 'ran'
                  ? t('toast.ran', {
                      size: formatSize(run.data.reclaimed_bytes),
                    })
                  : (run.data.reason ?? t('report.empty'))}
              </p>
            ) : null}
            {preview.error ? (
              <p role="alert" className="text-sm text-tone-danger">
                {preview.error.message}
              </p>
            ) : null}
          </>
        ) : null}
      </CardContent>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('autopilot.confirmTitle')}
        description={t('autopilot.confirmBody')}
        consequences={items}
        confirmLabel={t('actions.runNow')}
        tone="destructive"
        pending={run.isPending}
        error={run.error?.message}
        onConfirm={() => {
          run.mutate(undefined, {
            onSuccess: () => {
              preview.reset()
              setConfirming(false)
            },
          })
        }}
      />
    </Card>
  )
}

// ref: 2b005c65ed1b
