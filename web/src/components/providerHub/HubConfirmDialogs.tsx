import type { RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from '@tanstack/react-router'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { isBorrowedKeyConflict } from '@/lib/apiError'
import { providerDisplayName } from '@/lib/nodeProviders/displayName'
import type { ProviderHub } from '@/lib/providerHub'
import {
  useDisconnectProviderHub,
  useUninstallProviderHub,
} from '@/queries/providerHub'
import { activeServerCount } from './hubActionRules'

type Props = {
  hub: ProviderHub
  open: boolean
  onOpenChange: (open: boolean) => void
  returnFocusRef: RefObject<HTMLElement | null>
}

function errorText(err: unknown, hint: string): string {
  const msg = err instanceof Error && err.message ? err.message : ''
  return msg ? `${msg} ${hint}` : hint
}

// The dialog unmounts its trigger focus, so the menu button gets it back explicitly.
function useClose(
  onOpenChange: (o: boolean) => void,
  ref: RefObject<HTMLElement | null>,
) {
  return (next: boolean) => {
    onOpenChange(next)
    if (!next) setTimeout(() => ref.current?.focus(), 0)
  }
}

export function HubDisconnectDialog({
  hub,
  open,
  onOpenChange,
  returnFocusRef,
}: Props) {
  const { t } = useTranslation('extensions', { keyPrefix: 'hubActions' })
  const name = providerDisplayName(hub.provider)
  const disconnect = useDisconnectProviderHub(hub.provider.id)
  const { t: tCommon } = useTranslation('common')
  const inUse = isBorrowedKeyConflict(disconnect.error)
  const close = useClose(onOpenChange, returnFocusRef)
  const change = (next: boolean) => {
    if (!next) disconnect.reset()
    close(next)
  }
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={change}
      tone="destructive"
      title={t('disconnect.title', { name })}
      description={t('disconnect.stays')}
      consequences={[t('disconnect.stops')]}
      requireTyped={name}
      confirmLabel={
        inUse ? tCommon('forceAction.disconnect') : t('disconnect.confirm')
      }
      pendingLabel={t('disconnect.pending')}
      pending={disconnect.isPending}
      error={
        disconnect.isError
          ? inUse
            ? disconnect.error?.message
            : errorText(disconnect.error, t('disconnect.fix'))
          : null
      }
      onConfirm={() =>
        disconnect.mutate(() => {
          toast.add({
            type: 'success',
            title: t('disconnect.done', { name }),
          })
          change(false)
        }, inUse)
      }
    />
  )
}

export function HubUninstallDialog({
  hub,
  open,
  onOpenChange,
  returnFocusRef,
}: Props) {
  const { t } = useTranslation('extensions', { keyPrefix: 'hubActions' })
  const navigate = useNavigate()
  const name = providerDisplayName(hub.provider)
  const uninstall = useUninstallProviderHub(hub.provider.id)
  const inUse = activeServerCount(hub)
  const change = useClose(onOpenChange, returnFocusRef)
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={change}
      tone="destructive"
      title={t('uninstall.title', { name })}
      description={t('uninstall.body')}
      consequences={[
        t('uninstall.stops'),
        t('uninstall.credential'),
        t('uninstall.stays'),
      ]}
      requireTyped={name}
      confirmLabel={t('uninstall.confirm')}
      pendingLabel={t('uninstall.pending')}
      pending={uninstall.isPending}
      confirmDisabled={inUse > 0}
      error={
        uninstall.isError
          ? errorText(uninstall.error, t('uninstall.fix'))
          : null
      }
      onConfirm={() =>
        uninstall.mutate(() => {
          toast.add({ type: 'success', title: t('uninstall.done', { name }) })
          onOpenChange(false)
          void navigate({ to: '/hubs' })
        })
      }
    >
      {inUse > 0 ? (
        <p role="status" className="text-sm text-tone-warning">
          {t('reason.inUse', { count: inUse })}
        </p>
      ) : null}
    </ConfirmDialog>
  )
}

// ref: dc95fab12240
