import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { DatabaseGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { formatSize } from '../lib/format'
import { formatRelativeTime } from '../lib/relativeTime'
import {
  useAppBuildCache,
  useClearAppBuildCache,
  useReclaimAppBuildCache,
} from '../queries/appBuildCache'
import { useAbilities } from '@/hooks/useAbilities'

export function AppBuildCacheRow({
  appName,
  bare = false,
}: {
  appName: string
  bare?: boolean
}) {
  const { t } = useTranslation('appBuildCache')
  const [confirming, setConfirming] = useState(false)
  const { data, error } = useAppBuildCache(appName)
  const clear = useClearAppBuildCache(appName)
  const [reclaiming, setReclaiming] = useState(false)
  const reclaim = useReclaimAppBuildCache(appName)
  const { can } = useAbilities()

  // 501 means this control plane has no builder; the row would only confuse.
  if (error || !data) return null

  const empty = data.record_count === 0

  function onReclaim() {
    reclaim.mutate(undefined, {
      onSuccess: (res) => {
        setReclaiming(false)
        toast.add({
          title:
            res.removed_count > 0
              ? t('reclaimed', { size: formatSize(res.freed_bytes) })
              : t('reclaimNothing'),
          type: 'success',
        })
      },
    })
  }

  function onConfirm() {
    clear.mutate(undefined, {
      onSuccess: (res) => {
        setConfirming(false)
        toast.add({
          title: t('cleared', { size: formatSize(res.freed_bytes) }),
          type: 'success',
        })
      },
    })
  }

  return (
    <section
      className={`flex flex-wrap items-center justify-between gap-2${bare ? '' : ' border-t pt-4'}`}
    >
      <p className="flex items-center gap-2 text-sm">
        <DatabaseGlassIcon aria-hidden="true" className="size-5" />
        <span className="font-medium">{t('label')}</span>
        <span className="text-muted-foreground">
          {empty
            ? t('empty')
            : t('summary', {
                size: formatSize(data.size_bytes),
                used: data.last_used_at
                  ? formatRelativeTime(data.last_used_at)
                  : t('neverUsed'),
              })}
        </span>
      </p>
      {empty ? null : (
        <div className="flex flex-wrap items-center gap-2">
          {can('deploy') ? (
            <Button
              size="sm"
              variant="outline"
              disabled={data.in_use}
              onClick={() => setReclaiming(true)}
            >
              {t('reclaim')}
            </Button>
          ) : null}
          <Button
            size="sm"
            variant="outline"
            disabled={data.in_use}
            onClick={() => setConfirming(true)}
          >
            {t('clear')}
          </Button>
          {data.in_use ? (
            <span className="text-xs text-muted-foreground">{t('inUse')}</span>
          ) : null}
        </div>
      )}
      <ConfirmDialog
        open={reclaiming}
        onOpenChange={(open) => {
          if (!open) {
            setReclaiming(false)
            reclaim.reset()
          }
        }}
        title={t('reclaimTitle')}
        description={t('reclaimBody')}
        confirmLabel={t('reclaim')}
        pendingLabel={t('reclaimPending')}
        pending={reclaim.isPending}
        error={reclaim.error?.message ?? null}
        onConfirm={onReclaim}
      />
      <ConfirmDialog
        open={confirming}
        onOpenChange={(open) => {
          if (!open) {
            setConfirming(false)
            clear.reset()
          }
        }}
        title={t('confirmTitle')}
        description={t('confirmBody')}
        confirmLabel={t('clear')}
        pendingLabel={t('clearing')}
        pending={clear.isPending}
        error={clear.error?.message ?? null}
        onConfirm={onConfirm}
      />
    </section>
  )
}
