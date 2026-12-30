import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { LoadError } from '@/components/LoadError'
import { SettingRow, SettingRows } from '@/components/ui/setting-row'
import { toast } from '@/components/ui/toast'
import { formatTime } from '@/lib/formatDate'
import { isHiddenLoadError, routeErrorMessage } from '../../lib/apiError'
import { usePairings, useRevokePairing } from '../../queries/pairings'

export function PendingPairingsCard() {
  const { t } = useTranslation('settings')
  const { data, error, refetch } = usePairings()
  const revoke = useRevokePairing()
  const [revoking, setRevoking] = useState<NonNullable<typeof data>[number]>()
  if (!data && error && !isHiddenLoadError(error)) {
    return <LoadError error={error} onRetry={() => void refetch()} />
  }
  if (!data || data.length === 0) return null

  return (
    <SettingRows>
      {data.map((p) => (
        <SettingRow
          key={`${p.kind}:${p.id}`}
          title={<span className="font-mono text-xs">{p.id}</span>}
          badge={
            <Badge variant="muted">{t(`pendingPairings.kind.${p.kind}`)}</Badge>
          }
          description={t('pendingPairings.expires', {
            when: formatTime(new Date(p.expires_at)),
          })}
        >
          <Button
            type="button"
            size="sm"
            variant="secondary"
            disabled={revoke.isPending}
            onClick={() => setRevoking(p)}
          >
            {t('pendingPairings.revoke')}
          </Button>
        </SettingRow>
      ))}
      <ConfirmDialog
        open={!!revoking}
        onOpenChange={(open) => {
          if (!open) setRevoking(undefined)
        }}
        title={t('pendingPairings.revokeTitle')}
        description={t('pendingPairings.revokeBody', {
          id: revoking?.id ?? '',
        })}
        confirmLabel={t('pendingPairings.revoke')}
        tone="destructive"
        pending={revoke.isPending}
        onConfirm={() => {
          if (!revoking) return
          revoke.mutate(revoking, {
            onSuccess: () => {
              setRevoking(undefined)
              toast.add({
                title: t('pendingPairings.revoked'),
                type: 'success',
              })
            },
            onError: (err) =>
              toast.add({ title: routeErrorMessage(err), type: 'error' }),
          })
        }}
      />
    </SettingRows>
  )
}

// ref: c83f1b277ac0
