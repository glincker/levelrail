import { lazy, Suspense, useId, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { CopyGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useAbilities } from '@/hooks/useAbilities'
import { WebhookAttempts } from '../webhookAttempts/WebhookAttempts'
import { useCopyToClipboard } from '@/hooks/useCopyToClipboard'
import {
  BUCKET_EVENTS,
  useBucketWebhookDeliveries,
  useBucketWebhooks,
  useCreateBucketWebhook,
  useDeleteBucketWebhook,
  type BucketWebhook,
} from '../../queries/bucketWebhooks'

const BucketResendFailed = lazy(
  () => import('../webhookCatchup/BucketResendFailed'),
)

const EVENT_KEY = {
  'object.created': 'events.created',
  'object.deleted': 'events.deleted',
} as const

function Deliveries({
  bucketId,
  id,
}: Readonly<{ bucketId: string; id: string }>) {
  const { t } = useTranslation('bucketWebhooks')
  const q = useBucketWebhookDeliveries(bucketId, id, true)
  if (q.isPending) {
    return <p className="text-xs text-muted-foreground">{t('loading')}</p>
  }
  if (q.isError) {
    return (
      <p role="alert" className="text-xs text-destructive">
        {q.error.message}
      </p>
    )
  }
  if (q.data.length === 0) {
    return (
      <p className="text-xs text-muted-foreground">{t('deliveries.empty')}</p>
    )
  }
  return (
    <ul className="space-y-1 text-xs">
      {q.data.slice(0, 10).map((d) => (
        <li key={d.id} className="flex flex-wrap items-center gap-2">
          <Badge variant={d.state === 'delivered' ? 'success' : 'warning'}>
            {d.state}
          </Badge>
          <code className="font-mono">{d.event_type}</code>
          <span className="text-muted-foreground">
            {t('deliveries.attempts', { count: d.attempts })}
          </span>
          {d.status_code > 0 ? (
            <span className="font-mono text-muted-foreground">
              {d.status_code}
            </span>
          ) : null}
          {d.last_error ? (
            <span className="text-destructive">{d.last_error}</span>
          ) : null}
        </li>
      ))}
    </ul>
  )
}

function WebhookRow({
  bucketId,
  hook,
  canWrite,
}: Readonly<{ bucketId: string; hook: BucketWebhook; canWrite: boolean }>) {
  const { t } = useTranslation('bucketWebhooks')
  const remove = useDeleteBucketWebhook(bucketId)
  const [open, setOpen] = useState(false)
  return (
    <li className="space-y-2 px-3 py-2 text-sm">
      <div className="flex flex-wrap items-center gap-2">
        <code className="font-mono text-xs break-all">{hook.url}</code>
        {hook.events.map((e) => (
          <Badge key={e} variant="info">
            {e in EVENT_KEY ? t(EVENT_KEY[e as keyof typeof EVENT_KEY]) : e}
          </Badge>
        ))}
        {hook.prefix ? <Badge variant="muted">{hook.prefix}</Badge> : null}
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="ml-auto"
          aria-expanded={open}
          onClick={() => {
            setOpen(!open)
          }}
        >
          {open ? t('deliveries.hide') : t('deliveries.show')}
        </Button>
        {canWrite ? (
          <ConfirmAction
            title={t('deleteTitle')}
            consequences={[t('deleteConsequence')]}
            confirmLabel={t('delete')}
            pending={remove.isPending}
            error={remove.isError ? remove.error.message : null}
            onOpenChange={() => {
              remove.reset()
            }}
            onConfirm={(close) => {
              remove.mutate(hook.id, { onSuccess: close })
            }}
            trigger={(openDialog) => (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                aria-label={t('deleteLabel', { url: hook.url })}
                onClick={openDialog}
              >
                <TrashGlassIcon className="size-4" aria-hidden="true" />
              </Button>
            )}
          />
        ) : null}
      </div>
      {open ? (
        <>
          <Deliveries bucketId={bucketId} id={hook.id} />
          {canWrite ? (
            <Suspense fallback={null}>
              <BucketResendFailed bucketId={bucketId} hookId={hook.id} />
            </Suspense>
          ) : null}
          <WebhookAttempts kind="bucket" targetId={hook.id} />
        </>
      ) : null}
    </li>
  )
}

function SecretNotice({
  secret,
  onDismiss,
}: Readonly<{ secret: string; onDismiss: () => void }>) {
  const { t } = useTranslation('bucketWebhooks')
  const { copied, copy } = useCopyToClipboard()
  return (
    <Alert role="status">
      <AlertDescription className="space-y-2">
        <p>{t('secret.once')}</p>
        <div className="flex flex-wrap items-center gap-2">
          <code className="font-mono text-xs break-all">{secret}</code>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              copy(secret)
            }}
          >
            <CopyGlassIcon className="size-4" aria-hidden="true" />
            {copied ? t('secret.copied') : t('secret.copy')}
          </Button>
          <Button type="button" size="sm" variant="ghost" onClick={onDismiss}>
            {t('secret.dismiss')}
          </Button>
        </div>
      </AlertDescription>
    </Alert>
  )
}

/** BucketWebhooksSection lists and manages the signed object event webhooks of one bucket. */
export function BucketWebhooksSection({
  bucketId,
}: Readonly<{ bucketId: string }>) {
  const { t } = useTranslation('bucketWebhooks')
  const ids = useId()
  const { can } = useAbilities()
  const canWrite = can('write')
  const list = useBucketWebhooks(bucketId)
  const create = useCreateBucketWebhook(bucketId)
  const [url, setUrl] = useState('')
  const [prefix, setPrefix] = useState('')
  const [events, setEvents] = useState<string[]>([...BUCKET_EVENTS])
  const [secret, setSecret] = useState<string | null>(null)

  const ready = url.trim() !== '' && events.length > 0

  function toggle(e: string, on: boolean) {
    setEvents(on ? [...events, e] : events.filter((x) => x !== e))
  }

  function onSubmit(ev: FormEvent) {
    ev.preventDefault()
    if (!canWrite || !ready) return
    create.mutate(
      { url: url.trim(), events, prefix: prefix.trim() },
      {
        onSuccess: (res) => {
          setSecret(res.signing_secret)
          setUrl('')
          setPrefix('')
        },
      },
    )
  }

  return (
    <section className="space-y-3" aria-label={t('title')}>
      <div className="space-y-0.5">
        <h3 className="text-sm font-medium">{t('title')}</h3>
        <p className="text-xs text-muted-foreground">{t('description')}</p>
      </div>
      {secret ? (
        <SecretNotice
          secret={secret}
          onDismiss={() => {
            setSecret(null)
          }}
        />
      ) : null}
      {list.isPending ? (
        <p className="text-sm text-muted-foreground">{t('loading')}</p>
      ) : list.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {list.error.message}
        </p>
      ) : list.data.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('empty')}</p>
      ) : (
        <ul className="divide-y rounded-md border">
          {list.data.map((h) => (
            <WebhookRow
              key={h.id}
              bucketId={bucketId}
              hook={h}
              canWrite={canWrite}
            />
          ))}
        </ul>
      )}
      {canWrite ? (
        <form
          onSubmit={onSubmit}
          aria-label={t('addTitle')}
          className="flex flex-wrap items-end gap-2"
        >
          <div className="flex min-w-48 flex-1 flex-col gap-1">
            <Label htmlFor={`${ids}-url`}>{t('url')}</Label>
            <Input
              id={`${ids}-url`}
              type="url"
              value={url}
              placeholder={t('phUrl')}
              onChange={(e) => {
                setUrl(e.target.value)
              }}
            />
          </div>
          <div className="flex w-32 flex-col gap-1">
            <Label htmlFor={`${ids}-prefix`}>{t('prefix')}</Label>
            <Input
              id={`${ids}-prefix`}
              value={prefix}
              placeholder={t('phPrefix')}
              onChange={(e) => {
                setPrefix(e.target.value)
              }}
            />
          </div>
          <fieldset className="flex items-center gap-3 pb-2">
            <legend className="sr-only">{t('eventsLabel')}</legend>
            {BUCKET_EVENTS.map((e) => (
              <label key={e} className="flex items-center gap-1.5 text-sm">
                <Checkbox
                  checked={events.includes(e)}
                  onCheckedChange={(on) => {
                    toggle(e, on)
                  }}
                />
                {t(EVENT_KEY[e])}
              </label>
            ))}
          </fieldset>
          <Button type="submit" size="sm" disabled={!ready || create.isPending}>
            {create.isPending ? t('adding') : t('add')}
          </Button>
        </form>
      ) : (
        <p className="text-xs text-muted-foreground">{t('needAbility')}</p>
      )}
      {create.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {create.error.message}
        </p>
      ) : null}
    </section>
  )
}

// ref: 4df77d27253b
