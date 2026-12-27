import { useId, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { CodeBlock } from '@/components/ui/code-block'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { formatAbsolute } from '../../lib/dateFormat'
import { useInviteServerLink } from '../../queries/serverLinks'
import { defaultLinkAddress } from './serverLinksModel'
import { shownError, useStepUp } from './useStepUp'

export function InviteDialog({
  onClose,
  onCompare,
}: Readonly<{ onClose: () => void; onCompare: (id: string) => void }>) {
  const { t } = useTranslation('serverLinks')
  const formId = useId()
  const invite = useInviteServerLink()
  const stepUp = useStepUp()
  const [name, setName] = useState(() => t('invite.defaultName'))
  const [address, setAddress] = useState(() =>
    defaultLinkAddress(window.location.hostname),
  )
  const made = invite.data
  const error = shownError(invite.error)

  const send = () => {
    invite.mutate(
      { name: name.trim(), address: address.trim() },
      { onError: stepUp.onError(send) },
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
      keepOpenOnOutsidePress={made !== undefined}
      title={t('invite.title')}
      subtitle={t(made ? 'invite.copyNow' : 'invite.subtitle')}
    >
      {made ? (
        <div className="space-y-3">
          <CodeBlock
            code={made.invitation}
            label={t('invite.code')}
            wrap
            wrapToggle={false}
            maxHeight="sm"
          />
          {made.link.pairing_expires_at ? (
            <p className="text-xs text-muted-foreground">
              {t('invite.expires', {
                at: formatAbsolute(new Date(made.link.pairing_expires_at)),
              })}
            </p>
          ) : null}
        </div>
      ) : (
        <form id={formId} onSubmit={submit} className="grid gap-3">
          <Field>
            <FieldLabel>{t('field.name')}</FieldLabel>
            <Input
              required
              maxLength={64}
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel>{t('invite.address')}</FieldLabel>
            <Input
              required
              autoComplete="off"
              value={address}
              onChange={(e) => setAddress(e.target.value)}
            />
          </Field>
          <p className="text-xs text-muted-foreground">
            {t('invite.addressHint')}
          </p>
          {error ? <FieldError>{error}</FieldError> : null}
        </form>
      )}
      <ModalFooter>
        <Button type="button" variant="ghost" onClick={onClose}>
          {t(made ? 'close' : 'cancel')}
        </Button>
        {made ? (
          <Button type="button" onClick={() => onCompare(made.link.id)}>
            {t('compare')}
          </Button>
        ) : (
          <Button type="submit" form={formId} disabled={invite.isPending}>
            {t('invite.submit')}
          </Button>
        )}
      </ModalFooter>
      {stepUp.dialog}
    </ModalShell>
  )
}

// ref: 0c33736fbbce
