import { lazy, Suspense, useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TrashGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Label } from '@/components/ui/label'
import { toast } from '@/components/ui/toast'
import { ApiError } from '../../lib/apiError'
import {
  isWorkloadsRefusal,
  useDestroyNodeProvision,
  useNodeProvisions,
} from '../../queries/nodeProvision'
import { useDestroyedNotice } from './useDestroyedNotice'

const RetireServerDialog = lazy(() => import('./RetireServerDialog'))

// Repeats the plain destroy, never with force, until the provider confirms.
export function CheckDestroyAgain({
  provisionId,
  name,
  label,
  onDestroyed,
}: {
  provisionId: string
  name: string
  label?: string
  onDestroyed?: () => void
}) {
  const { t } = useTranslation(['nodes', 'nodeRetire'])
  const destroy = useDestroyNodeProvision()
  const notifyDestroyed = useDestroyedNotice()

  return (
    <span className="flex flex-wrap items-center gap-2">
      <Button
        type="button"
        variant="outline"
        size="sm"
        writeAction
        disabled={destroy.isPending}
        onClick={() => {
          destroy.mutate(
            { id: provisionId },
            {
              onSuccess: (res) => {
                if (res.status !== 'destroyed') {
                  toast.add({
                    title: t('nodeRetire:destroy.stillRemoving', { name }),
                    type: 'warning',
                  })
                  return
                }
                toast.add({
                  title: t('nodeRetire:destroy.destroyed', { name }),
                  type: 'success',
                })
                notifyDestroyed()
                onDestroyed?.()
              },
            },
          )
        }}
      >
        {destroy.isPending
          ? t('nodeRetire:destroy.checking')
          : (label ?? t('nodeRetire:destroy.checkAgain'))}
      </Button>
      {destroy.isError ? (
        <span role="alert" className="text-xs text-tone-warning">
          {isWorkloadsRefusal(destroy.error)
            ? t('nodeRetire:destroy.stillRemovingWorkloads', { name })
            : destroy.error instanceof ApiError && destroy.error.status === 424
              ? t('nodeRetire:destroy.kept', { reason: destroy.error.message })
              : t('nodeRetire:outcome.unconfirmed', {
                  reason: destroy.error.message,
                })}
        </span>
      ) : null}
    </span>
  )
}

// Shown only for nodes this control plane created at a cloud provider, so a
// registered or SSH node never offers a destroy it cannot perform.
export function DestroyServerAction({ nodeId }: { nodeId: string }) {
  const { t } = useTranslation(['nodes', 'nodeRetire'])
  const navigate = useNavigate()
  const provisions = useNodeProvisions()
  const destroy = useDestroyNodeProvision()
  const [open, setOpen] = useState(false)
  const [force, setForce] = useState(false)
  const [retiring, setRetiring] = useState(false)

  const notifyDestroyed = useDestroyedNotice()
  const toNodes = () => {
    void navigate({ to: '/nodes' })
  }

  const rows = provisions.data?.filter((p) => p.node_id === nodeId) ?? []
  const provision = rows.find((p) => p.status !== 'destroyed') ?? rows[0]
  if (!provision) return null

  const destroying = provision.status === 'destroying'
  const destroyed = provision.status === 'destroyed'

  const needsForce = isWorkloadsRefusal(destroy.error)
  // 424 (server not identified) keeps the server; a 502 may hide an accepted destroy.
  const kept = destroy.error instanceof ApiError && destroy.error.status === 424
  const otherError =
    destroy.isError && !needsForce
      ? kept
        ? t('nodeRetire:destroy.kept', { reason: destroy.error.message })
        : destroy.error.message
      : null

  const close = (next: boolean) => {
    setOpen(next)
    if (!next) {
      destroy.reset()
      setForce(false)
    }
  }

  return (
    <>
      {destroying ? (
        <span role="status" className="flex items-center gap-2">
          <Badge variant="warning">
            {t('nodeRetire:destroy.statusDestroying')}
          </Badge>
          <span className="text-xs text-muted-foreground">
            {t('nodeRetire:destroy.stillRemovingNote')}
          </span>
        </span>
      ) : null}
      {destroyed ? (
        <Badge variant="muted">{t('nodeRetire:destroy.statusDestroyed')}</Badge>
      ) : null}
      {destroying ? null : (
        <Button
          type="button"
          variant="destructive"
          size="sm"
          onClick={() => {
            setRetiring(true)
          }}
        >
          <TrashGlassIcon className="size-5" aria-hidden="true" />
          {t('nodeRetire:trigger')}
        </Button>
      )}
      {destroying ? (
        <CheckDestroyAgain
          provisionId={provision.id}
          name={provision.name}
          onDestroyed={toNodes}
        />
      ) : null}
      {destroying || destroyed ? null : (
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            setOpen(true)
          }}
        >
          {t('nodeRetire:destroy.trigger')}
        </Button>
      )}
      <ConfirmDialog
        open={open}
        onOpenChange={close}
        tone="destructive"
        title={t('nodeRetire:destroy.title', { name: provision.name })}
        description={t('nodeRetire:destroy.description', {
          provider: provision.provider,
        })}
        requireTyped={provision.name}
        confirmLabel={t('nodeRetire:destroy.confirm')}
        pendingLabel={t('nodeRetire:destroy.destroying')}
        pending={destroy.isPending}
        confirmDisabled={needsForce && !force}
        error={otherError}
        onConfirm={() => {
          destroy.mutate(
            { id: provision.id, force: needsForce && force },
            {
              onSuccess: (res) => {
                close(false)
                if (res.status !== 'destroyed') {
                  toast.add({
                    title: t('nodeRetire:destroy.stillRemoving', {
                      name: provision.name,
                    }),
                    type: 'warning',
                  })
                  return
                }
                toast.add({
                  title: t('nodeRetire:destroy.destroyed', {
                    name: provision.name,
                  }),
                  type: 'success',
                })
                notifyDestroyed()
                toNodes()
              },
            },
          )
        }}
      >
        {needsForce ? (
          <div className="space-y-2">
            <Alert variant="destructive">
              <TriangleAlertGlassIcon
                className="text-tone-warning"
                size="1.7em"
              />
              <AlertTitle>{t('nodeRetire:destroy.workloadsTitle')}</AlertTitle>
              <AlertDescription>
                {t('nodeRetire:destroy.workloadsBody')}
              </AlertDescription>
            </Alert>
            <div className="flex items-center gap-2">
              <Checkbox
                id="provision-destroy-force"
                checked={force}
                onCheckedChange={(v) => {
                  setForce(v === true)
                }}
              />
              <Label htmlFor="provision-destroy-force" className="font-normal">
                {t('nodeRetire:destroy.force')}
              </Label>
            </div>
          </div>
        ) : null}
      </ConfirmDialog>
      {retiring ? (
        <Suspense fallback={null}>
          <RetireServerDialog
            nodeId={nodeId}
            onClose={() => {
              setRetiring(false)
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}
