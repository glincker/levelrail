import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TrashGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Label } from '@/components/ui/label'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '@/hooks/useIsRoot'
import { ApiError } from '@/lib/apiError'
import type { HubServer } from '@/lib/providerHub'
import {
  isWorkloadsRefusal,
  useConfirmNodeProvisionGone,
  useDestroyNodeProvision,
  useNodeProvisions,
} from '@/queries/nodeProvision'
import { CheckDestroyAgain } from '../nodes/DestroyServerAction'

function OptIn({
  id,
  label,
  checked,
  onChange,
}: {
  id: string
  label: string
  checked: boolean
  onChange: (v: boolean) => void
}) {
  return (
    <div className="flex items-start gap-2">
      <Checkbox
        id={id}
        checked={checked}
        onCheckedChange={(v) => {
          onChange(v === true)
        }}
      />
      <Label htmlFor={id} className="font-normal">
        {label}
      </Label>
    </div>
  )
}

export function HubServerRowActions({ server }: { server: HubServer }) {
  const { t } = useTranslation('hubs', {
    keyPrefix: 'providerHub.rowActions',
  })
  const isRoot = useIsRoot()
  const confirm = useConfirmNodeProvisionGone()
  const destroy = useDestroyNodeProvision()
  const [open, setOpen] = useState<'confirm' | 'destroy' | null>(null)
  const [checked, setChecked] = useState(false)
  const [force, setForce] = useState(false)
  const [found, setFound] = useState(false)
  // The hub reports a server being destroyed as active, so ask the provision list.
  const provisions = useNodeProvisions(isRoot && server.state === 'active')

  const unknown = server.state === 'unknown_outcome'
  const failed = server.state === 'failed' && server.countedInBudget
  const { provisionId: id, name } = server
  const destroying =
    server.state === 'active' &&
    !!provisions.data?.some((p) => p.id === id && p.status === 'destroying')
  if (!isRoot || (!unknown && !failed && !destroying)) return null

  const needsCheck =
    confirm.error instanceof ApiError &&
    confirm.error.code === 'console_check_required'
  const needsForce = isWorkloadsRefusal(destroy.error)

  // 424 means the server was not destroyed; a 502 may hide an accepted destroy.
  const kept = destroy.error instanceof ApiError && destroy.error.status === 424

  const close = () => {
    setOpen(null)
    setChecked(false)
    setForce(false)
    confirm.reset()
    destroy.reset()
  }

  return (
    <div className="flex flex-wrap items-center justify-end gap-2 sm:col-span-5">
      {found ? (
        <p role="status" className="mr-auto text-xs text-tone-warning">
          {t('stillExists', { name })}
        </p>
      ) : null}
      {destroying ? (
        <>
          <p role="status" className="mr-auto text-xs text-tone-warning">
            {t('stillRemoving', { name })}
          </p>
          <CheckDestroyAgain provisionId={id} name={name} />
        </>
      ) : null}
      {unknown ? (
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            setOpen('confirm')
          }}
        >
          {t('confirmGone')}
        </Button>
      ) : null}
      {failed || found ? (
        <Button
          type="button"
          variant="destructive"
          size="sm"
          onClick={() => {
            setOpen('destroy')
          }}
        >
          <TrashGlassIcon className="size-4" aria-hidden="true" />
          {t('destroy')}
        </Button>
      ) : null}
      <ConfirmDialog
        open={open === 'confirm'}
        onOpenChange={close}
        title={t('confirmTitle', { name })}
        description={t('confirmBody')}
        confirmLabel={t('confirmGone')}
        pendingLabel={t('checking')}
        pending={confirm.isPending}
        confirmDisabled={needsCheck && !checked}
        error={confirm.error?.message}
        onConfirm={() => {
          confirm.mutate(
            { id, forceConsoleChecked: needsCheck && checked },
            {
              onSuccess: (res) => {
                close()
                // A 200 also covers "the server exists", which releases nothing.
                const gone = res.status === 'destroyed'
                setFound(!gone)
                if (gone) {
                  toast.add({
                    title: t('released', { name }),
                    type: 'success',
                  })
                }
              },
            },
          )
        }}
      >
        {needsCheck ? (
          <OptIn
            id={`console-checked-${id}`}
            label={t('consoleChecked')}
            checked={checked}
            onChange={setChecked}
          />
        ) : null}
      </ConfirmDialog>
      <ConfirmDialog
        open={open === 'destroy'}
        onOpenChange={close}
        tone="destructive"
        title={t('destroyTitle', { name })}
        description={t('destroyBody')}
        requireTyped={name}
        confirmLabel={t('destroyConfirm')}
        pendingLabel={t('destroying')}
        pending={destroy.isPending}
        confirmDisabled={needsForce && !force}
        error={
          kept
            ? t('kept', { reason: destroy.error?.message })
            : destroy.error?.message
        }
        onConfirm={() => {
          destroy.mutate(
            { id, force: needsForce && force },
            {
              onSuccess: (res) => {
                close()
                setFound(false)
                const gone = res.status === 'destroyed'
                toast.add({
                  title: gone
                    ? t('destroyed', { name })
                    : t('stillRemoving', { name }),
                  type: gone ? 'success' : 'warning',
                })
              },
            },
          )
        }}
      >
        {needsForce ? (
          <OptIn
            id={`destroy-force-${id}`}
            label={t('force')}
            checked={force}
            onChange={setForce}
          />
        ) : null}
      </ConfirmDialog>
    </div>
  )
}

// ref: 510738078efa
