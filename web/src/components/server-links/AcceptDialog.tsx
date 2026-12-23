import { useId, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Textarea } from '@/components/ui/textarea'
import { useAcceptServerLink } from '../../queries/serverLinks'
import { shownError, useStepUp } from './useStepUp'

export function AcceptDialog({
  onClose,
  onCompare,
}: Readonly<{ onClose: () => void; onCompare: (id: string) => void }>) {
  const { t } = useTranslation('serverLinks')
  const formId = useId()
  const accept = useAcceptServerLink()
  const stepUp = useStepUp()
  const [name, setName] = useState(() => t('accept.defaultName'))
  const [invitation, setInvitation] = useState('')
  const error = shownError(accept.error)

  const send = () => {
    accept.mutate(
      { name: name.trim(), invitation: invitation.trim() },
      {
        onSuccess: (res) => onCompare(res.link.id),
        onError: stepUp.onError(send),
      },
    )
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    send()
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('accept.title')}
      subtitle={t('accept.subtitle')}
    >
      <form id={formId} onSubmit={submit} className="grid gap-3">
        <Field>
          <FieldLabel>{t('accept.code')}</FieldLabel>
          <Textarea
            required
            rows={4}
            autoComplete="off"
            spellCheck={false}
            className="font-mono text-xs break-all"
            value={invitation}
            onChange={(e) => setInvitation(e.target.value)}
          />
        </Field>
        <Field>
          <FieldLabel>{t('field.name')}</FieldLabel>
          <Input
            required
            maxLength={64}
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
        </Field>
        {error ? <FieldError>{error}</FieldError> : null}
      </form>
      <ModalFooter>
        <Button type="button" variant="ghost" onClick={onClose}>
          {t('cancel')}
        </Button>
        <Button type="submit" form={formId} disabled={accept.isPending}>
          {t('accept.submit')}
        </Button>
      </ModalFooter>
      {stepUp.dialog}
    </ModalShell>
  )
}

// ref: cd7394f83318
