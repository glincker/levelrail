import { useState } from 'react'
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

// The single key every other secret this control plane stores depends
// on (see docs/master-key-rotation.md), so this gets the same
// type-to-confirm friction RestoreVolumeBackupDialog's own comment
// establishes for the most consequential actions in this dashboard,
// plus a new-key input: unlike a plain confirm dialog, the operator
// must supply the new key's own value (generated ahead of time, the
// same file-based flow "levelrail-cli secrets rotate-master-key
// --new-key-file" already uses), this dialog only wraps the same POST
// /api/v1/system/master-key/rotate call with a paste target instead of
// a file read.
//
// Unlike every other dialog in this codebase, a successful rotation
// does not auto-close: result.persistedToFile and result.warning are
// operationally critical (a false persistedToFile means the operator
// must update APP_MASTER_KEY themselves before the next restart, or
// every secret becomes unreadable), so they're shown as a panel the
// operator has to explicitly dismiss, not a toast that can be missed.
export function RotateMasterKeyDialog() {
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
          Rotate master key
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
                Master key rotated
              </DialogTitle>
              <DialogDescription>
                Rotated at {formatDateTime(new Date(result.rotatedAt))}. Every
                stored secret was re-wrapped under the new key; nothing else
                changed.
              </DialogDescription>
            </ModalHeader>
            {result.persistedToFile ? (
              <Alert>
                <CircleCheckGlassIcon
                  className="text-tone-success"
                  size="1.4em"
                />
                <AlertTitle>Written to the master key file</AlertTitle>
                <AlertDescription>
                  This control plane will pick up the new key automatically on
                  its next restart. No action needed.
                </AlertDescription>
              </Alert>
            ) : (
              <Alert variant="destructive">
                <TriangleAlertGlassIcon
                  className="text-tone-warning"
                  size="1.7em"
                />
                <AlertTitle>Not persisted to disk</AlertTitle>
                <AlertDescription>
                  {result.warning ??
                    'The new key was applied live but not written to a key file (env-sourced master key, or the file write failed). You must update APP_MASTER_KEY (or the key file) with the new value yourself before this control plane next restarts, or it will be unable to read any stored secret.'}
                </AlertDescription>
              </Alert>
            )}
            {result.persistedToFile && result.warning ? (
              <Alert variant="destructive">
                <TriangleAlertGlassIcon
                  className="text-tone-warning"
                  size="1.7em"
                />
                <AlertTitle>Follow-up needed</AlertTitle>
                <AlertDescription>{result.warning}</AlertDescription>
              </Alert>
            ) : null}
            {result.rebind ? (
              <p className="text-sm text-muted-foreground">
                Bound {result.rebind.rebound} legacy secret value(s) to their
                slot, {result.rebind.remaining} remaining.
              </p>
            ) : null}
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
              <DialogTitle className="flex items-center gap-1.5 text-destructive">
                <TriangleAlertGlassIcon
                  className="size-6 text-tone-warning"
                  aria-hidden="true"
                />
                Rotate the master key?
              </DialogTitle>
              <DialogDescription>
                Re-wraps every stored secret (app env vars, SMTP credentials,
                git provider app secrets, backup target credentials, and more)
                under a new master key, live, without a restart. Keep the
                current key available until this succeeds: a rotation that fails
                partway through needs it to retry. See{' '}
                <HelpLink
                  path="/master-key-rotation"
                  label="the rotation guide"
                  variant="inline"
                  className="text-sm"
                />{' '}
                before doing this for the first time.
              </DialogDescription>
            </ModalHeader>

            <Field>
              <FieldLabel htmlFor="master-key-new-value">
                New master key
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
                  aria-label={revealKey ? 'Hide value' : 'Show value'}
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
                Generated ahead of time (the same value{' '}
                <code className="font-mono">
                  {activeClient()} secrets rotate-master-key --new-key-file
                </code>{' '}
                reads from a file). Never sent anywhere but this request.
              </p>
            </Field>

            <Field>
              <FieldLabel htmlFor="master-key-confirm-phrase">
                Type &ldquo;{CONFIRM_PHRASE}&rdquo; to confirm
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
              <p className="text-sm text-destructive">{rotate.error.message}</p>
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
                disabled={!confirmed || rotate.isPending}
                onClick={() => {
                  rotate.mutate(newKey.trim(), {
                    onSuccess: (rotated) => {
                      setResult(rotated)
                    },
                  })
                }}
              >
                {rotate.isPending ? 'Rotating...' : 'Rotate now'}
              </Button>
            </ModalFooter>
          </>
        )}
      </div>
    </ModalShell>
  )
}
