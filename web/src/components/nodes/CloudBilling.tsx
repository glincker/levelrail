import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TrashGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import {
  useDestroyNodeProvision,
  useNodeProvisions,
} from '../../queries/nodeProvision'
import type { NodeProviderSizeResource } from '../../types/nodeProvision'

// Removing a node never touches the provider, so the machine keeps billing.
export function CloudStillBillsNote({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t } = useTranslation('nodeRetire')
  const provisions = useNodeProvisions()
  const cloud = provisions.data?.find(
    (p) => p.node_id === nodeId && p.status !== 'destroyed',
  )
  if (!cloud) return null
  return (
    <Alert variant="destructive">
      <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
      <AlertDescription>
        {t('cloudBill.deleteNode', { provider: cloud.provider })}
      </AlertDescription>
    </Alert>
  )
}

// The list price the provider API returned, repeated before anything is bought.
export function CloudPriceRow({
  size,
}: Readonly<{ size: NodeProviderSizeResource | undefined }>) {
  const { t } = useTranslation(['nodeRetire', 'nodes'])
  if (!size?.price_monthly) return null
  const usd = size.currency === 'USD'
  return (
    <>
      <dt className="text-muted-foreground">{t('cloudBill.price')}</dt>
      <dd className="tabular-nums">
        {usd ? '$' : ''}
        {size.price_monthly}
        {size.currency && !usd ? ` ${size.currency}` : ''}
        {t('nodes:wizard.cloud.perMonth')}
      </dd>
    </>
  )
}

// A failed create with no node may still hold a machine at the provider.
export function RemoveFailedProvision({
  id,
  name,
  provider,
}: Readonly<{ id: string; name: string; provider: string }>) {
  const { t } = useTranslation('nodeRetire')
  const destroy = useDestroyNodeProvision()
  const [open, setOpen] = useState(false)

  return (
    <>
      <Button
        type="button"
        variant="destructive"
        size="sm"
        writeAction
        onClick={() => {
          setOpen(true)
        }}
      >
        <TrashGlassIcon className="size-4" aria-hidden="true" />
        {t('cloudBill.remove')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={(next) => {
          setOpen(next)
          if (!next) destroy.reset()
        }}
        tone="destructive"
        title={t('cloudBill.removeTitle', { name })}
        description={t('cloudBill.removeBody', { provider })}
        confirmLabel={t('cloudBill.remove')}
        pendingLabel={t('destroy.destroying')}
        pending={destroy.isPending}
        error={destroy.error?.message ?? null}
        onConfirm={() => {
          destroy.mutate(
            { id },
            {
              onSuccess: (res) => {
                setOpen(false)
                const gone = res.status === 'destroyed'
                toast.add({
                  title: gone
                    ? t('destroy.destroyed', { name })
                    : t('destroy.stillRemoving', { name }),
                  type: gone ? 'success' : 'warning',
                })
              },
            },
          )
        }}
      />
    </>
  )
}

// ref: 9ca145143fb0
