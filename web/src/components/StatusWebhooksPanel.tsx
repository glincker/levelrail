import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { lazy, Suspense, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CirclePlusGlassIcon,
  TrashGlassIcon,
  InboxGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { LoadError } from '@/components/LoadError'
import {
  WEBHOOK_EVENTS,
  type StatusWebhook,
  useCreateStatusWebhook,
  useDeleteStatusWebhook,
  useStatusWebhookAction,
  useStatusSubPages,
  useStatusWebhookDeliveries,
  useStatusWebhooks,
  useTestStatusWebhook,
} from '../queries/statusPage'
import {
  FIELD_RESOURCES,
  fieldDescriptorsQueryOptions,
} from '../queries/fieldDescriptors'
import { DescriptorFields } from './DescriptorFields'
import { VerifyRequests } from './eventWebhooks/VerifyRequests'
import { formatDateTime } from '@/lib/formatDate'
import { TruncatedText } from '@/components/ui/TruncatedText'

const StatusCatchUp = lazy(() => import('./webhookCatchup/StatusCatchUp'))

function SecretBanner({
  secret,
  onDismiss,
}: {
  secret: string
  onDismiss: () => void
}) {
  const { t } = useTranslation('statusPage')
  return (
    <div
      role="status"
      className="space-y-2 rounded-lg border border-border bg-muted p-3 text-sm"
    >
      <p className="font-medium text-foreground">{t('webhooks.secretTitle')}</p>
      <p className="text-xs text-muted-foreground">
        {t('webhooks.secretHint')}
      </p>
      <code className="block break-all rounded bg-background p-2 font-mono text-xs">
        {secret}
      </code>
      <Button type="button" variant="outline" size="sm" onClick={onDismiss}>
        {t('webhooks.secretDone')}
      </Button>
    </div>
  )
}

function DeliveryLog({ id }: { id: string }) {
  const { t } = useTranslation('statusPage')
  const { data, isLoading, error, refetch } = useStatusWebhookDeliveries(
    id,
    true,
  )
  if (isLoading) return <ListSkeleton rows={2} />
  if (!data && error) {
    return <LoadError error={error} onRetry={() => void refetch()} />
  }
  if (!data || data.length === 0) {
    return (
      <p className="text-xs text-muted-foreground">{t('webhooks.logEmpty')}</p>
    )
  }
  return (
    <div className="overflow-x-auto">
      <table
        aria-label={t('a11y.tables.statusWebhooks', { ns: 'common' })}
        className="w-full text-left text-xs"
      >
        <thead className="text-muted-foreground">
          <tr>
            <th className="py-1 pr-2 font-medium">{t('webhooks.logWhen')}</th>
            <th className="py-1 pr-2 font-medium">{t('webhooks.logEvent')}</th>
            <th className="py-1 pr-2 font-medium">{t('webhooks.logState')}</th>
            <th className="py-1 pr-2 font-medium">{t('webhooks.logCode')}</th>
            <th className="py-1 font-medium">{t('webhooks.logError')}</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-border">
          {data.map((d) => (
            <tr key={d.id}>
              <td className="py-1 pr-2">
                {formatDateTime(new Date(d.created_at))}
              </td>
              <td className="py-1 pr-2">{d.event_type}</td>
              <td className="py-1 pr-2">
                {d.state} ({d.attempts})
              </td>
              <td className="py-1 pr-2">{d.status_code || '-'}</td>
              <td className="py-1 break-all">{d.last_error ?? ''}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

// The stored reason written when the server pauses a failing subscriber itself.
const AUTO_PAUSE_REASON = 'too many consecutive failures'

function PausedNotice({ reason }: Readonly<{ reason?: string }>) {
  const { t } = useTranslation('eventWebhooks')
  if (!reason) return null
  if (reason !== AUTO_PAUSE_REASON) {
    return <p className="text-xs text-muted-foreground">{reason}</p>
  }
  return (
    <p role="alert" className="text-xs text-destructive">
      {t('verify.autoPaused')}
    </p>
  )
}

function WebhookRow({
  hook,
  onSecret,
}: {
  hook: StatusWebhook
  onSecret: (secret: string) => void
}) {
  const { t } = useTranslation('statusPage')
  const pages = useStatusSubPages()
  const pageTitle = Array.isArray(pages.data)
    ? pages.data.find((p) => p.id === hook.page_id)?.title
    : undefined
  const [showLog, setShowLog] = useState(false)
  const [testNote, setTestNote] = useState('')
  const action = useStatusWebhookAction()
  const test = useTestStatusWebhook()
  const del = useDeleteStatusWebhook()
  const [resumed, setResumed] = useState(false)
  const [removing, setRemoving] = useState<string | null>(null)
  const [rotating, setRotating] = useState(false)
  const events =
    hook.events.length === 0 ? t('webhooks.allEvents') : hook.events.join(', ')

  const runTest = () => {
    test.mutate(hook.id, {
      onSuccess: (r) => {
        setTestNote(
          r.delivered
            ? t('webhooks.testOk', { code: r.status_code })
            : t('webhooks.testFailed', { error: r.error ?? '' }),
        )
        setShowLog(true)
      },
    })
  }

  return (
    <li className="space-y-2 py-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="min-w-0">
          <TruncatedText
            as="p"
            text={hook.label || hook.url}
            className="truncate text-sm font-medium text-foreground"
          />
          <TruncatedText
            as="p"
            text={hook.url}
            className="truncate text-xs text-muted-foreground"
          />
          <p className="text-xs text-muted-foreground">{events}</p>
          {pageTitle ? (
            <p className="text-xs text-muted-foreground">
              {t('webhooks.onPage', { title: pageTitle })}
            </p>
          ) : null}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Badge variant={hook.paused ? 'muted' : 'success'}>
            {hook.paused ? t('webhooks.paused') : t('webhooks.active')}
          </Badge>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={runTest}
            disabled={test.isPending}
          >
            {t('webhooks.test')}
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() =>
              action.mutate(
                { id: hook.id, action: hook.paused ? 'resume' : 'pause' },
                { onSuccess: (h) => setResumed(!h.paused) },
              )
            }
          >
            {hook.paused ? t('webhooks.resume') : t('webhooks.pause')}
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => setRotating(true)}
          >
            {t('webhooks.rotate')}
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => setShowLog((v) => !v)}
          >
            {t('webhooks.log')}
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            aria-label={t('webhooks.delete', { name: hook.label || hook.url })}
            onClick={() => setRemoving(hook.id)}
          >
            <TrashGlassIcon className="size-5" aria-hidden="true" />
          </Button>
        </div>
      </div>
      {hook.paused ? <PausedNotice reason={hook.paused_reason} /> : null}
      {testNote ? <p className="text-xs text-foreground">{testNote}</p> : null}
      {showLog ? <DeliveryLog id={hook.id} /> : null}
      {hook.paused ? null : (
        <Suspense fallback={null}>
          <StatusCatchUp hookId={hook.id} autoOpen={resumed} />
        </Suspense>
      )}
      <ConfirmDialog
        open={rotating}
        onOpenChange={setRotating}
        title={t('webhooks.rotateTitle', { name: hook.label || hook.url })}
        description={t('webhooks.rotateBody')}
        confirmLabel={t('webhooks.rotate')}
        tone="destructive"
        pending={action.isPending}
        onConfirm={() => {
          action.mutate(
            { id: hook.id, action: 'rotate' },
            {
              onSuccess: (h) => {
                if (h.signing_secret) onSecret(h.signing_secret)
              },
              onSettled: () => setRotating(false),
            },
          )
        }}
      />
      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(open) => {
          if (!open) {
            setRemoving(null)
            del.reset()
          }
        }}
        title={t('webhooks.confirmTitle', { name: hook.label || hook.url })}
        description={t('webhooks.confirmBody')}
        confirmLabel={t('webhooks.confirmAction')}
        tone="destructive"
        pending={del.isPending}
        error={del.isError ? del.error.message : null}
        onConfirm={() => {
          if (!removing) return
          del.mutate(removing, {
            onSuccess: () => {
              setRemoving(null)
            },
          })
        }}
      />
    </li>
  )
}

export function StatusWebhooksPanel() {
  const { t } = useTranslation('statusPage')
  // Registry keys come from the server, so they cannot be checked at compile time.
  const tKey = t as (key: string) => string
  const { data, isLoading, error, refetch } = useStatusWebhooks()
  const create = useCreateStatusWebhook()
  const { data: descriptors } = useQuery({
    ...fieldDescriptorsQueryOptions(FIELD_RESOURCES.statusWebhook),
    retry: false,
  })
  const fields = descriptors?.fields ?? []
  const [values, setValues] = useState<Record<string, string>>({})
  const url = values.url ?? ''
  const label = values.label ?? ''
  const [events, setEvents] = useState<string[]>([])
  const [secret, setSecret] = useState('')
  const [pageId, setPageId] = useState('')
  const pages = useStatusSubPages()
  const subPages = Array.isArray(pages.data) ? pages.data : []

  if (isLoading) return <ListSkeleton rows={2} />
  if (error) {
    return <LoadError error={error} onRetry={() => void refetch()} />
  }

  const toggle = (e: string) =>
    setEvents((cur) =>
      cur.includes(e) ? cur.filter((x) => x !== e) : [...cur, e],
    )

  const submit = (ev: React.FormEvent) => {
    ev.preventDefault()
    create.mutate(
      {
        url: url.trim(),
        label: label.trim(),
        events,
        ...(pageId ? { page_id: pageId } : {}),
      },
      {
        onSuccess: (h) => {
          setSecret(h.signing_secret ?? '')
          setValues({})
          setEvents([])
          setPageId('')
        },
      },
    )
  }

  return (
    <div className="space-y-4">
      <p className="text-sm text-muted-foreground">{t('webhooks.intro')}</p>
      <VerifyRequests kind="status" />
      {secret ? (
        <SecretBanner secret={secret} onDismiss={() => setSecret('')} />
      ) : null}
      <form
        onSubmit={submit}
        className="space-y-3 rounded-lg border border-border p-3"
      >
        {fields.length === 0 ? (
          <p role="alert" className="text-sm text-destructive">
            {t('webhooks.fieldsFailed')}
          </p>
        ) : (
          <div className="grid gap-3 sm:grid-cols-2">
            <DescriptorFields
              fields={fields}
              values={values}
              onChange={(key, value) => {
                setValues((cur) => ({ ...cur, [key]: value }))
              }}
              idPrefix="status-webhook"
              renderField={(f) =>
                f.key === 'events' ? (
                  <fieldset
                    key={f.id}
                    className="flex flex-wrap gap-x-4 gap-y-1 sm:col-span-2"
                  >
                    <legend className="sr-only">{t('webhooks.events')}</legend>
                    {WEBHOOK_EVENTS.map((e) => (
                      <label
                        key={e}
                        className="flex items-center gap-1.5 text-xs text-muted-foreground"
                      >
                        <input
                          type="checkbox"
                          checked={events.includes(e)}
                          onChange={() => toggle(e)}
                        />
                        {e}
                      </label>
                    ))}
                    <p className="w-full text-xs text-muted-foreground">
                      {tKey(f.help_key)}
                    </p>
                  </fieldset>
                ) : undefined
              }
            />
          </div>
        )}
        {subPages.length > 0 ? (
          <label className="flex flex-wrap items-center gap-2 text-sm">
            {t('webhooks.page')}
            <select
              value={pageId}
              onChange={(e) => setPageId(e.target.value)}
              className="h-9 rounded-md border border-input bg-background px-2"
            >
              <option value="">{t('webhooks.mainPage')}</option>
              {subPages.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.title}
                </option>
              ))}
            </select>
          </label>
        ) : null}
        <Button type="submit" disabled={create.isPending || url.trim() === ''}>
          <CirclePlusGlassIcon className="size-5" aria-hidden="true" />
          {t('webhooks.add')}
        </Button>
        {create.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {create.error.message}
          </p>
        ) : null}
      </form>
      {data && data.length > 0 ? (
        <ul className="divide-y divide-border">
          {data.map((h) => (
            <WebhookRow key={h.id} hook={h} onSecret={setSecret} />
          ))}
        </ul>
      ) : (
        <EmptyState
          compact
          icon={<InboxGlassIcon className="size-5" />}
          title={t('webhooks.empty')}
        />
      )}
    </div>
  )
}
