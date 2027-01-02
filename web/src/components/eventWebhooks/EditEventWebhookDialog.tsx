import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { useDiscardConfirm } from '@/hooks/useUnsavedGuard'
import {
  useEventWebhookTypes,
  useUpdateEventWebhook,
} from '../../queries/eventWebhooks'
import type { EventWebhook } from '../../types/eventWebhooks'
import { EventTypePicker } from './EventTypePicker'

// Mounted only while open, so the fields always start from the saved webhook.
export function EditEventWebhookDialog({
  webhook,
  onClose,
}: {
  webhook: EventWebhook
  onClose: () => void
}) {
  const { t } = useTranslation('eventWebhooks')
  const update = useUpdateEventWebhook()
  const { data: types } = useEventWebhookTypes()
  const [name, setName] = useState(webhook.name)
  const [url, setUrl] = useState(webhook.url)
  const [events, setEvents] = useState(webhook.events.join(', '))

  const discard = useDiscardConfirm(
    name !== webhook.name ||
      url !== webhook.url ||
      events !== webhook.events.join(', '),
    onClose,
  )

  function submit(e: React.FormEvent) {
    e.preventDefault()
    update.mutate(
      {
        id: webhook.id,
        body: {
          name: name.trim(),
          url: url.trim(),
          // An empty list subscribes to every event.
          events: events
            .split(',')
            .map((v) => v.trim())
            .filter(Boolean),
        },
      },
      { onSuccess: onClose },
    )
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) discard.requestClose()
      }}
      size="md"
      keepOpenOnOutsidePress
      focusBody
    >
      <ModalHeader>
        <DialogTitle>{t('edit.title', { name: webhook.name })}</DialogTitle>
        <DialogDescription>{t('edit.description')}</DialogDescription>
      </ModalHeader>
      <form onSubmit={submit} className="space-y-4">
        <Field>
          <FieldLabel htmlFor="hook-edit-name">{t('form.name')}</FieldLabel>
          <Input
            id="hook-edit-name"
            value={name}
            onChange={(e) => {
              setName(e.target.value)
            }}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="hook-edit-url">{t('form.url')}</FieldLabel>
          <Input
            id="hook-edit-url"
            type="url"
            value={url}
            onChange={(e) => {
              setUrl(e.target.value)
            }}
          />
        </Field>
        {types ? (
          <EventTypePicker types={types} value={events} onChange={setEvents} />
        ) : (
          <Field>
            <FieldLabel htmlFor="hook-edit-events">
              {t('form.events')}
            </FieldLabel>
            <Input
              id="hook-edit-events"
              value={events}
              placeholder={t('form.eventsPlaceholder')}
              onChange={(e) => {
                setEvents(e.target.value)
              }}
            />
            <FieldDescription>{t('form.eventsHint')}</FieldDescription>
          </Field>
        )}
        {update.isError ? (
          <Alert variant="destructive">
            <AlertDescription>{update.error.message}</AlertDescription>
          </Alert>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={discard.requestClose}
          >
            {t('form.cancel')}
          </Button>
          <Button
            type="submit"
            disabled={!name.trim() || !url.trim() || update.isPending}
          >
            {update.isPending ? t('edit.saving') : t('edit.save')}
          </Button>
        </ModalFooter>
      </form>
      {discard.node}
    </ModalShell>
  )
}

// ref: 3f5e556a537b
