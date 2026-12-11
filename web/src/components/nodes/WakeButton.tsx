import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { SunGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { toast } from '@/components/ui/toast'
import { useNodeWake, useWakeNode } from '../../queries/nodeWake'
import type { NodeResource } from '../../types/nodeDetail'
import { formatDateTime } from '@/lib/formatDate'

// Offered only for an offline node, since a packet to a running machine does nothing.
export function WakeButton({ node }: { node: NodeResource }) {
  const { t } = useTranslation('nodes')
  const wake = useNodeWake(node.id)
  const send = useWakeNode(node.id)
  const [open, setOpen] = useState(false)
  const [mac, setMac] = useState('')

  if (node.status !== 'offline' || !wake.data) return null
  const configured = wake.data.configured
  const lastWake = wake.data.last_wake_at

  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => {
          setOpen(true)
        }}
      >
        <SunGlassIcon className="size-4.5" aria-hidden="true" />
        {t('wake.trigger')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={(next) => {
          setOpen(next)
          if (!next) send.reset()
        }}
        title={t('wake.title', { name: node.name })}
        description={t('wake.description')}
        confirmLabel={configured ? t('wake.confirm') : t('wake.saveAndWake')}
        pendingLabel={t('wake.sending')}
        pending={send.isPending}
        confirmDisabled={!configured && mac.trim() === ''}
        error={send.error?.message ?? null}
        onConfirm={() => {
          send.mutate(configured ? {} : { mac: mac.trim() }, {
            onSuccess: () => {
              setOpen(false)
              toast.add({ title: t('wake.sent'), type: 'success' })
            },
          })
        }}
      >
        {configured ? (
          <p className="text-sm text-muted-foreground">
            {lastWake
              ? t('wake.lastWake', { at: formatDateTime(lastWake) })
              : t('wake.target', { mac: wake.data.mac })}
          </p>
        ) : (
          <div className="space-y-1">
            <Label htmlFor="wake-mac">{t('wake.macLabel')}</Label>
            <Input
              id="wake-mac"
              value={mac}
              placeholder={t('wake.macPlaceholder')}
              onChange={(e) => {
                setMac(e.target.value)
              }}
            />
          </div>
        )}
      </ConfirmDialog>
    </>
  )
}

// ref: 6ac91f472719
