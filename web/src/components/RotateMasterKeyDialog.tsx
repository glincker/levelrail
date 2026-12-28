import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  EyeGlassIcon,
  EyeOffGlassIcon,
  KeyGlassIcon,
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
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { HelpLink } from './HelpLink'
import { useRotateMasterKey } from '../queries/masterKey'
import type { RotateMasterKeyResult } from '../queries/masterKey'
import { activeClient } from '../lib/cliCommand'
import { formatDateTime } from '@/lib/formatDate'

const CONFIRM_PHRASE = 'ROTATE'

// The single key every other secret depends on, so it takes type-to-confirm
// plus a pasted new key. A successful rotation does not auto-close:
// persistedToFile and warning tell the operator whether they must update the
// key themselves before the next restart, too important for a toast.
export function RotateMasterKeyDialog() {
  const { t } = useTranslation('encryptionKeys')
  const [open, setOpen] = useState(false)
  const [confirmText, setConfirmText] = useState('')
  const [newKey, setNewKey] = useState('')
  const [revealKey, setRevealKey] = useState(false)
  const [result, setResult] = useState<RotateMasterKeyResult | null>(null)
  const rotate = useRotateMasterKey()

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setConfirmText('')
      setNewKey('')
      setRevealKey(false)
      setResult(null)
      rotate.reset()
    }
  }

  const confirmed = confirmText === CONFIRM_PHRASE && newKey.trim().length > 0

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="sm"
      trigger={
        <DialogTrigger render={<Button variant="outline" size="sm" />}>
          <KeyGlassIcon className="size-5" aria-hidden="true" />
          {t('rotateMaster.trigger')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        {result ? (
          <>
            <ModalHeader>
              <DialogTitle className="flex items-center gap-1.5">
                <CircleCheckGlassIcon
                  className="size-5 text-green-600 dark:text-green-400"
                  aria-hidden="true"
                />
                {t('rotateMaster.doneTitle')}
              </DialogTitle>
              <DialogDescription>
                {t('rotateMaster.doneDescription', {
                  at: formatDateTime(new Date(result.rotatedAt)),
                })}
              </DialogDescription>
            </ModalHeader>
            {result.persistedToFile ? (
              <Alert>
                <CircleCheckGlassIcon
                  className="text-tone-success"
                  size="1.4em"
                />
                <AlertTitle>{t('rotateMaster.writtenTitle')}</AlertTitle>
                <AlertDescription>
                  {t('rotateMaster.writtenBody')}
                </AlertDescription>
              </Alert>
            ) : (
              <Alert variant="destructive">
                <TriangleAlertGlassIcon
                  className="text-tone-warning"
                  size="1.7em"
                />
                <AlertTitle>{t('rotateMaster.notPersistedTitle')}</AlertTitle>
                <AlertDescription>
                  {result.warning ?? t('rotateMaster.notPersistedBody')}
                </AlertDescription>
              </Alert>
            )}
            {result.persistedToFile && result.warning ? (
              <Alert variant="destructive">
                <TriangleAlertGlassIcon
                  className="text-tone-warning"
                  size="1.7em"
                />
                <AlertTitle>{t('rotateMaster.followUp')}</AlertTitle>
                <AlertDescription>{result.warning}</AlertDescription>
              </Alert>
            ) : null}
            {result.rebind ? (
              <p className="text-sm text-muted-foreground">
                {t('rotateMaster.rebound', {
                  rebound: result.rebind.rebound,
                  remaining: result.rebind.remaining,
                })}
              </p>
            ) : null}
            <ModalFooter>
              <Button
                type="button"
                onClick={() => {
                  handleOpenChange(false)
                }}
              >
                {t('rotateMaster.done')}
              </Button>
            </ModalFooter>
          </>
        ) : (
          <>
            <ModalHeader>
              <DialogTitle className="flex items-center gap-1.5 text-destructive">
                <TriangleAlertGlassIcon
                  className="size-6 text-tone-warning"
                  aria-hidden="true"
                />
                {t('rotateMaster.title')}
              </DialogTitle>
              <DialogDescription>
                {t('rotateMaster.description')}{' '}
                <HelpLink
                  path="/master-key-rotation"
                  label={t('rotateMaster.guide')}
                  variant="inline"
                  className="text-sm"
                />
              </DialogDescription>
            </ModalHeader>

            <Field>
              <FieldLabel htmlFor="master-key-new-value">
                {t('rotateMaster.newKey')}
              </FieldLabel>
              <div className="relative">
                <Input
                  id="master-key-new-value"
                  type={revealKey ? 'text' : 'password'}
                  className="pr-9 font-mono"
                  autoComplete="off"
                  spellCheck={false}
                  placeholder="AGE-SECRET-KEY-1..."
                  value={newKey}
                  onChange={(event) => {
                    setNewKey(event.target.value)
                  }}
                />
                <button
                  type="button"
                  onClick={() => {
                    setRevealKey((v) => !v)
                  }}
                  aria-label={
                    revealKey ? t('rotateMaster.hide') : t('rotateMaster.show')
                  }
                  aria-pressed={revealKey}
                  className="absolute inset-y-0 right-0 flex w-9 items-center justify-center text-muted-foreground hover:text-foreground"
                >
                  {revealKey ? (
                    <EyeOffGlassIcon className="size-5" />
                  ) : (
                    <EyeGlassIcon className="size-5" />
                  )}
                </button>
              </div>
              <p className="text-xs text-muted-foreground">
                {t('rotateMaster.newKeyHint')}{' '}
                <code className="font-mono">
                  {activeClient()} secrets rotate-master-key --new-key-file
                </code>
              </p>
            </Field>

            <Field>
              <FieldLabel htmlFor="master-key-confirm-phrase">
                {t('rotateMaster.confirmLabel', { phrase: CONFIRM_PHRASE })}
              </FieldLabel>
              <Input
                id="master-key-confirm-phrase"
                autoComplete="off"
                spellCheck={false}
                value={confirmText}
                onChange={(event) => {
                  setConfirmText(event.target.value)
                }}
              />
            </Field>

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
                {t('rotateMaster.cancel')}
              </Button>
              <Button
                type="button"
                variant="destructive"
                disabled={!confirmed || rotate.isPending}
                onClick={() => {
                  rotate.mutate(newKey.trim(), {
                    onSuccess: (rotated) => {
                      setResult(rotated)
                    },
                  })
                }}
              >
                {rotate.isPending
                  ? t('rotateMaster.rotating')
                  : t('rotateMaster.submit')}
              </Button>
            </ModalFooter>
          </>
        )}
      </div>
    </ModalShell>
  )
}
