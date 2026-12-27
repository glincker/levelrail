import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Field, FieldLabel } from '@/components/ui/field'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { parseRecipients, recipientProblem } from '../lib/controlPlaneDr'
import {
  useAckControlPlaneEscrow,
  useBuildControlPlaneEscrow,
  type ControlPlaneDr,
  type ControlPlaneEscrowBundle,
} from '../queries/controlPlaneDr'

function saveTextFile(name: string, text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  URL.revokeObjectURL(url)
}

export function ControlPlaneDrEscrow({ status }: { status: ControlPlaneDr }) {
  const [open, setOpen] = useState(false)
  const [recipients, setRecipients] = useState('')
  const [upload, setUpload] = useState(false)
  const [bundle, setBundle] = useState<ControlPlaneEscrowBundle | null>(null)
  const build = useBuildControlPlaneEscrow()
  const ack = useAckControlPlaneEscrow()
  const { t: ts } = useTranslation('settingsSections')
  const { t } = useTranslation('controlPlaneReplica')
  // Closing the dialog before confirming must not force a second key download.
  const unconfirmed =
    status.escrow_generated_at !== undefined &&
    status.escrow_acked_at === undefined

  const override = parseRecipients(recipients)
  const problem = recipientProblem(override)
  const canGenerate = status.recipients.length > 0 || override.length > 0
  const close = () => {
    setOpen(false)
    setBundle(null)
    setRecipients('')
    setUpload(false)
    build.reset()
  }

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <p className="text-sm font-medium text-foreground">
            {t('escrow.title')}
          </p>
          <p className="text-xs text-muted-foreground">
            {t('escrow.help')}
            {status.escrow_acked_at !== undefined
              ? ` ${t('escrow.confirmed')}`
              : status.escrow_generated_at !== undefined
                ? ` ${t('escrow.unconfirmed')}`
                : ''}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          {unconfirmed ? (
            <Button
              variant="outline"
              size="sm"
              disabled={ack.isPending}
              onClick={() => {
                ack.mutate(undefined)
              }}
            >
              {ts('controlPlaneBackupPage.sections.offbox.confirmStored')}
            </Button>
          ) : null}
          <Button
            variant="outline"
            size="sm"
            onClick={() => {
              setOpen(true)
            }}
          >
            <KeyGlassIcon className="size-5" aria-hidden="true" />
            {t('escrow.button')}
          </Button>
        </div>
      </div>
      {!open && ack.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {ack.error.message}
        </p>
      ) : null}

      <ModalShell
        open={open}
        onOpenChange={(o) => {
          if (!o) close()
        }}
        size="md"
        title={t('escrow.dialogTitle')}
        subtitle={t('escrow.dialogSubtitle')}
        focusBody
      >
        <div className="grid gap-4">
          <div
            role="note"
            className="flex items-start gap-2 rounded-md border border-border bg-muted/40 p-3 text-sm text-muted-foreground"
          >
            <TriangleAlertGlassIcon
              className="mt-0.5 size-6 shrink-0 text-tone-warning"
              aria-hidden="true"
            />
            <span>{t('escrow.note')}</span>
          </div>
          {bundle === null ? (
            <>
              <Field>
                <FieldLabel htmlFor="cpdr-escrow-recipients">
                  {t('escrow.otherKeys')}
                </FieldLabel>
                <Textarea
                  id="cpdr-escrow-recipients"
                  className="font-mono text-xs"
                  placeholder={t('escrow.otherKeysPlaceholder')}
                  value={recipients}
                  onChange={(e) => {
                    setRecipients(e.target.value)
                  }}
                />
                {problem !== null ? (
                  <p className="text-sm text-destructive">
                    {t(`recipient.${problem.code}`, problem)}
                  </p>
                ) : null}
              </Field>
              <label className="flex items-center gap-2 text-sm">
                <Checkbox
                  checked={upload}
                  disabled={status.escrow_target_id === ''}
                  onCheckedChange={(c) => {
                    setUpload(c === true)
                  }}
                />
                {t('escrow.upload')}
                {status.escrow_target_id === ''
                  ? ` ${t('escrow.noneConfigured')}`
                  : ''}
              </label>
              {build.isError ? (
                <p className="text-sm text-destructive">
                  {build.error.message}
                </p>
              ) : null}
              <ModalFooter>
                <Button variant="outline" onClick={close}>
                  {t('escrow.cancel')}
                </Button>
                <Button
                  disabled={build.isPending || problem !== null || !canGenerate}
                  onClick={() => {
                    build.mutate(
                      { recipients: override, upload },
                      {
                        onSuccess: (b) => {
                          saveTextFile(
                            `escrow-${b.created_at.slice(0, 10)}.age`,
                            b.armored,
                          )
                          saveTextFile(
                            `escrow-${b.created_at.slice(0, 10)}.instructions.txt`,
                            b.instructions,
                          )
                          setBundle(b)
                        },
                      },
                    )
                  }}
                >
                  {build.isPending
                    ? t('escrow.generating')
                    : t('escrow.generate')}
                </Button>
              </ModalFooter>
            </>
          ) : (
            <>
              <p className="text-sm text-foreground">
                {t('escrow.downloaded', {
                  count: bundle.recipient_count,
                  fingerprint: bundle.fingerprint,
                })}
                {bundle.uploaded_key !== undefined
                  ? ` ${t('escrow.uploadedAs', { key: bundle.uploaded_key })}`
                  : ''}
              </p>
              {ack.isError ? (
                <p className="text-sm text-destructive">{ack.error.message}</p>
              ) : null}
              <ModalFooter>
                <Button variant="outline" onClick={close}>
                  {t('escrow.notStored')}
                </Button>
                <Button
                  disabled={ack.isPending}
                  onClick={() => {
                    ack.mutate(undefined, {
                      onSuccess: () => {
                        toast.add({
                          title: t('escrow.confirmedToast'),
                          type: 'success',
                        })
                        close()
                      },
                    })
                  }}
                >
                  {t('escrow.stored')}
                </Button>
              </ModalFooter>
            </>
          )}
        </div>
      </ModalShell>
    </div>
  )
}
