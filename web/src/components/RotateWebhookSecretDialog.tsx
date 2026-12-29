import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  CopyGlassIcon,
  RefreshCwGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { toast } from '@/components/ui/toast'
import { useRotateGitSourceWebhookSecret } from '../queries/gitSources'
import { formatDateTime } from '@/lib/formatDate'

// Confirm-dialog for POST /api/v1/apps/{name}/git-source/rotate-webhook-secret,
// mirroring RotateMeshKeyDialog's shape (open state reset on close,
// inline error, disabled-while-pending submit), extended with a reveal
// step: unlike a mesh key, the new value is a secret the operator must
// paste into the git provider's webhook settings, and it is never shown
// again once this dialog closes (gitSourceResource's own doc comment).
// With onClose the dialog opens at once and has no trigger: the caller owns it.
export function RotateWebhookSecretDialog({
  appName,
  onClose,
}: {
  appName: string
  onClose?: () => void
}) {
  const { t } = useTranslation('gitSource')
  const [open, setOpen] = useState(onClose !== undefined)
  const [graceUntil, setGraceUntil] = useState<string | null>(null)
  const [revealed, setRevealed] = useState<string | null>(null)
  const [copied, setCopied] = useState(false)
  const [revokeOld, setRevokeOld] = useState(false)
  const rotate = useRotateGitSourceWebhookSecret(appName)

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      rotate.reset()
      setRevealed(null)
      setGraceUntil(null)
      setCopied(false)
      setRevokeOld(false)
      onClose?.()
    }
  }

  function copySecret() {
    if (!revealed) return
    void copyText(revealed, () => {
      setCopied(true)
    })
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="sm"
      keepOpenOnOutsidePress={revealed !== null}
      trigger={
        onClose ? undefined : (
          <DialogTrigger
            render={<Button type="button" variant="outline" size="sm" />}
          >
            <RefreshCwGlassIcon className="size-5" aria-hidden="true" />
            Rotate secret
          </DialogTrigger>
        )
      }
      focusBody
    >
      <div className="grid gap-4">
        {revealed ? (
          <>
            <ModalHeader>
              <DialogTitle className="flex items-center gap-1.5">
                <CheckGlassIcon
                  className="size-5 text-emerald-600"
                  aria-hidden="true"
                />
                New webhook secret
              </DialogTitle>
              <DialogDescription>
                Copy this now and update the secret on the repository&apos;s
                webhook settings. It will not be shown again.
                {graceUntil
                  ? ` ${t('connected.rotateGrace', { time: formatDateTime(new Date(graceUntil)) })}`
                  : ` ${t('connected.rotateNoGrace')}`}
              </DialogDescription>
            </ModalHeader>
            <div className="flex items-center gap-2 rounded-lg border border-input bg-muted/50 p-2">
              <code className="min-w-0 flex-1 overflow-x-auto text-xs break-all">
                {revealed}
              </code>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={copySecret}
              >
                {copied ? (
                  <CheckGlassIcon size="1.4em" />
                ) : (
                  <CopyGlassIcon size="1.4em" />
                )}
                {copied ? 'Copied' : 'Copy'}
              </Button>
            </div>
            <ModalFooter>
              <Button
                type="button"
                onClick={() => {
                  handleOpenChange(false)
                }}
              >
                Done
              </Button>
            </ModalFooter>
          </>
        ) : (
          <>
            <ModalHeader>
              <DialogTitle className="flex items-center gap-1.5">
                <TriangleAlertGlassIcon
                  className="size-6 text-amber-600"
                  aria-hidden="true"
                />
                Rotate webhook secret?
              </DialogTitle>
              <DialogDescription>
                {t('connected.rotateDescription')}
              </DialogDescription>
            </ModalHeader>
            <label className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={revokeOld}
                onCheckedChange={(checked) => {
                  setRevokeOld(checked === true)
                }}
              />
              {t('connected.rotateRevokeOld')}
            </label>
            {rotate.isError ? (
              <p role="alert" className="text-sm text-destructive">
                {rotate.error.message}
              </p>
            ) : null}
            <ModalFooter>
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  handleOpenChange(false)
                }}
              >
                Cancel
              </Button>
              <Button
                type="button"
                variant="destructive"
                disabled={rotate.isPending}
                onClick={() => {
                  rotate.mutate(revokeOld, {
                    onSuccess: (resource) => {
                      if (resource.webhook_secret) {
                        setRevealed(resource.webhook_secret)
                      }
                      setGraceUntil(resource.webhook_secret_grace_until ?? null)
                      toast.add({
                        title: 'Webhook secret rotated.',
                        type: 'success',
                      })
                    },
                  })
                }}
              >
                {rotate.isPending ? 'Rotating...' : 'Rotate secret'}
              </Button>
            </ModalFooter>
          </>
        )}
      </div>
    </ModalShell>
  )
}
