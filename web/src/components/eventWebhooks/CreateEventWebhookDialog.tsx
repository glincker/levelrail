import { LoadError } from '@/components/LoadError'
import { lazy, Suspense, useState } from 'react'
import { CopyCommandButton } from '../CopyCommandButton'
import { activeClient } from '../../lib/cliCommand'
import { eventWebhookCommand } from '../../lib/createCommands'
import { WhyDisabled } from '../WhyDisabled'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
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
import {
  useCreateEventWebhook,
  useEventWebhookTypes,
} from '../../queries/eventWebhooks'
import { EventTypePicker } from './EventTypePicker'
import { ChatUrlHint } from './chatUrlHint'
import {
  FIELD_RESOURCES,
  fieldDescriptorsQueryOptions,
} from '../../queries/fieldDescriptors'
import { DescriptorFields } from '../DescriptorFields'

const NewWebhookTest = lazy(() => import('./NewWebhookTest'))

export function CreateEventWebhookDialog() {
  const { t } = useTranslation('eventWebhooks')
  const create = useCreateEventWebhook()
  const [open, setOpen] = useState(false)
  const fieldSet = useQuery({
    ...fieldDescriptorsQueryOptions(FIELD_RESOURCES.eventWebhook),
    retry: false,
  })
  const descriptors = fieldSet.data
  const fields = descriptors?.fields ?? []
  const typeList = useEventWebhookTypes(open)
  const types = typeList.data
  const [values, setValues] = useState<Record<string, string>>({})
  const name = values.name ?? ''
  const url = values.url ?? ''
  const events = values.events ?? ''
  const [secret, setSecret] = useState<string | null>(null)

  function reset() {
    setValues({})
    setSecret(null)
    create.reset()
  }

  const command =
    fields.length === 0 || name.trim() === '' || url.trim() === ''
      ? null
      : eventWebhookCommand(activeClient(), {
          name: name.trim(),
          url: url.trim(),
          events: events
            .split(',')
            .map((v) => v.trim())
            .filter(Boolean),
        })

  function submit(e: React.FormEvent) {
    e.preventDefault()
    const list = events
      .split(',')
      .map((v) => v.trim())
      .filter(Boolean)
    create.mutate(
      {
        name: name.trim(),
        url: url.trim(),
        enabled: true,
        ...(list.length > 0 ? { events: list } : {}),
      },
      {
        onSuccess: (created) => {
          setSecret(created.signing_secret ?? null)
        },
      },
    )
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) reset()
      }}
      size="md"
      keepOpenOnOutsidePress={secret !== null || name !== '' || url !== ''}
      trigger={
        <DialogTrigger render={<Button />}>
          <PlusGlassIcon className="size-5" aria-hidden="true" />
          {t('add')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('form.title')}</DialogTitle>
          <DialogDescription>{t('form.description')}</DialogDescription>
        </ModalHeader>
        {secret ? (
          <div className="space-y-4">
            <Alert>
              <AlertDescription className="space-y-1">
                <span className="block">{t('card.secretOnce')}</span>
                <code className="block break-all font-mono text-xs">
                  {secret}
                </code>
              </AlertDescription>
            </Alert>
            {create.data ? (
              <Suspense fallback={null}>
                <NewWebhookTest webhook={create.data} />
              </Suspense>
            ) : null}
            <ModalFooter>
              <Button
                onClick={() => {
                  setOpen(false)
                  reset()
                }}
              >
                {t('form.done')}
              </Button>
            </ModalFooter>
          </div>
        ) : (
          <form onSubmit={submit} className="space-y-4">
            {fields.length === 0 ? (
              <Alert variant="destructive">
                <AlertDescription>{t('form.fieldsFailed')}</AlertDescription>
              </Alert>
            ) : (
              <DescriptorFields
                fields={
                  types ? fields.filter((f) => f.key !== 'events') : fields
                }
                values={values}
                onChange={(key, value) => {
                  setValues((cur) => ({ ...cur, [key]: value }))
                }}
                idPrefix="hook"
              />
            )}
            <ChatUrlHint url={url} name={name} />
            {types && fields.length > 0 ? (
              <EventTypePicker
                types={types}
                value={events}
                onChange={(value) => {
                  setValues((cur) => ({ ...cur, events: value }))
                }}
              />
            ) : null}
            {fieldSet.isError && !fieldSet.data ? (
              <LoadError
                error={fieldSet.error}
                onRetry={() => void fieldSet.refetch()}
              />
            ) : null}
            {typeList.isError && !typeList.data ? (
              <LoadError
                error={typeList.error}
                onRetry={() => void typeList.refetch()}
              />
            ) : null}
            {create.isError ? (
              <Alert variant="destructive">
                <AlertDescription>{create.error.message}</AlertDescription>
              </Alert>
            ) : null}
            <ModalFooter
              status={
                <WhyDisabled
                  reasons={[
                    fields.length === 0 && 'loading',
                    name.trim() === '' && 'name',
                    url.trim() === '' && 'url',
                  ]}
                />
              }
            >
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  setOpen(false)
                }}
              >
                {t('form.cancel')}
              </Button>
              <CopyCommandButton command={command} />
              <Button
                type="submit"
                disabled={
                  fields.length === 0 ||
                  name.trim() === '' ||
                  url.trim() === '' ||
                  create.isPending
                }
              >
                {create.isPending ? t('form.submitting') : t('form.submit')}
              </Button>
            </ModalFooter>
          </form>
        )}
      </div>
    </ModalShell>
  )
}
