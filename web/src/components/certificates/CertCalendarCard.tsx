import { LoadError } from '@/components/LoadError'
import { CopyButton } from '@/components/ui/copy-button'
import { useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CalendarClockGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { formatDateTime } from '@/lib/formatDate'
import { notificationChannelListQueryOptions } from '../../queries/notificationChannels'
import {
  useRuntimeSettings,
  useSetRuntimeSetting,
} from '../../queries/runtimeSettings'
import {
  calendarTokensQueryOptions,
  useCreateCalendarToken,
  useRevokeCalendarToken,
  useTestDigest,
  type CalendarScope,
  type CreatedCalendarToken,
} from '../../queries/tlsCalendar'
import { RuntimeNumberSettings } from './RuntimeNumberSettings'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { serverUrl, useServerBase } from '../../lib/serverAddress'
import { NoChannelsLink } from '../NoChannelsLink'

const ALARM_KEY = 'tls.calendar.alarm_days'
const ENABLED_KEY = 'tls.digest.enabled'
const CHANNELS_KEY = 'tls.digest.channel_ids'
const DIGEST_NUMBER_KEYS = [
  'tls.digest.weekday',
  'tls.digest.hour',
  'tls.digest.days_ahead',
]
const ALL_KEYS = [ALARM_KEY, ENABLED_KEY, CHANNELS_KEY]

function Failure({ error }: Readonly<{ error: Error | null }>) {
  return error ? (
    <p role="alert" className="text-xs text-tone-danger">
      {error.message}
    </p>
  ) : null
}

function NewFeed() {
  const { t } = useTranslation('certCalendar')
  const { base } = useServerBase()
  const create = useCreateCalendarToken()
  const [name, setName] = useState('')
  const [scope, setScope] = useState<CalendarScope>('counts')
  const [made, setMade] = useState<CreatedCalendarToken | null>(null)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!name.trim()) return
    create.mutate(
      { name: name.trim(), scope },
      {
        onSuccess: (tok) => {
          setMade(tok)
          setName('')
        },
      },
    )
  }

  return (
    <div className="space-y-2">
      <form onSubmit={submit} className="flex flex-wrap items-end gap-2">
        <div className="min-w-40 flex-1 space-y-1">
          <Label htmlFor="cal-name" className="text-xs">
            {t('feed.name')}
          </Label>
          <Input
            id="cal-name"
            value={name}
            maxLength={80}
            placeholder={t('feed.namePlaceholder')}
            onChange={(e) => {
              setName(e.target.value)
            }}
          />
        </div>
        <div role="group" aria-label={t('feed.scope')} className="flex gap-1">
          {(['counts', 'names'] as const).map((s) => (
            <Button
              key={s}
              type="button"
              size="sm"
              variant={scope === s ? 'default' : 'outline'}
              aria-pressed={scope === s}
              onClick={() => {
                setScope(s)
              }}
            >
              {t(`feed.scopes.${s}`)}
            </Button>
          ))}
        </div>
        <Button
          type="submit"
          size="sm"
          writeAction
          disabled={!name.trim() || create.isPending}
        >
          {t('feed.create')}
        </Button>
      </form>
      <p className="text-xs text-muted-foreground">
        {t(`feed.scopeHelp.${scope}`)}
      </p>
      {create.isError ? (
        <p role="alert" className="text-xs text-tone-danger">
          {create.error.message}
        </p>
      ) : null}
      {made ? (
        <div className="space-y-1 rounded-md border border-border bg-muted/40 p-2">
          <p className="text-xs font-medium">{t('feed.shownOnce')}</p>
          <div className="flex gap-2">
            <Input
              readOnly
              aria-label={t('feed.url')}
              value={serverUrl(base, made.path)}
              onFocus={(e) => {
                e.target.select()
              }}
            />
            <CopyButton value={serverUrl(base, made.path)}>
              {t('feed.copy')}
            </CopyButton>
          </div>
        </div>
      ) : null}
    </div>
  )
}

function TokenList() {
  const { t } = useTranslation('certCalendar')
  const q = useQuery(calendarTokensQueryOptions())
  const revoke = useRevokeCalendarToken()
  const tokens = q.data ?? []
  const [revoking, setRevoking] = useState<{
    id: string
    name: string
  } | null>(null)
  if (q.isError && !q.data) {
    return <LoadError error={q.error} onRetry={() => void q.refetch()} />
  }
  if (q.isPending) return null
  if (tokens.length === 0) {
    return <p className="text-xs text-muted-foreground">{t('feed.none')}</p>
  }
  return (
    <>
      <Failure error={revoke.error} />
      <ul className="divide-y divide-border rounded-md border border-border">
        {tokens.map((tok) => (
          <li
            key={tok.id}
            className="flex items-center gap-2 px-3 py-2 text-sm"
          >
            <TruncatedText
              as="span"
              text={tok.name}
              className="min-w-0 flex-1 truncate font-medium"
            />
            <Badge variant="outline">{t(`feed.scopes.${tok.scope}`)}</Badge>
            <span className="hidden text-xs text-muted-foreground sm:inline">
              {tok.last_used_at
                ? t('feed.lastUsed', {
                    when: formatDateTime(tok.last_used_at, undefined, ''),
                  })
                : t('feed.neverUsed')}
            </span>
            <Button
              type="button"
              size="icon-sm"
              variant="ghost"
              writeAction
              aria-label={t('feed.revoke', { name: tok.name })}
              disabled={revoke.isPending}
              onClick={() => {
                setRevoking({ id: tok.id, name: tok.name })
              }}
            >
              <TrashGlassIcon size="1em" />
            </Button>
          </li>
        ))}
      </ul>
      <ConfirmDialog
        open={revoking !== null}
        onOpenChange={(open) => {
          if (!open) setRevoking(null)
        }}
        tone="destructive"
        title={t('feed.confirmTitle', { name: revoking?.name ?? '' })}
        description={t('feed.confirmBody')}
        confirmLabel={t('feed.revoke', { name: revoking?.name ?? '' })}
        onConfirm={() => {
          if (revoking) revoke.mutate(revoking.id)
          setRevoking(null)
        }}
      />
    </>
  )
}

function AlarmDays({ value }: { value: string[] }) {
  const { t } = useTranslation('certCalendar')
  const save = useSetRuntimeSetting()
  const [draft, setDraft] = useState(value.join(', '))
  const parsed = draft
    .split(/[,\s]+/)
    .filter(Boolean)
    .map(Number)
  const valid =
    parsed.length > 0 &&
    parsed.every((n) => Number.isInteger(n) && n >= 0 && n <= 365)
  const changed = valid && parsed.join(',') !== value.join(',')
  return (
    <form
      className="space-y-1"
      onSubmit={(e) => {
        e.preventDefault()
        if (changed) save.mutate({ key: ALARM_KEY, value: parsed.map(String) })
      }}
    >
      <Label htmlFor="cal-alarms" className="text-xs">
        {t('alarms.label')}
      </Label>
      <div className="flex gap-2">
        <Input
          id="cal-alarms"
          value={draft}
          onChange={(e) => {
            setDraft(e.target.value)
          }}
        />
        <Button
          type="submit"
          size="sm"
          variant="outline"
          writeAction
          disabled={!changed || save.isPending}
        >
          {t('save')}
        </Button>
      </div>
      <p className="text-xs text-muted-foreground">{t('alarms.help')}</p>
      <Failure error={save.error} />
    </form>
  )
}

function DigestChannels({ selected }: { selected: string[] }) {
  const { t } = useTranslation('certCalendar')
  const save = useSetRuntimeSetting()
  const channels = useQuery(notificationChannelListQueryOptions())
  const list = (channels.data ?? []).filter((c) => c.enabled)
  if (channels.isError && !channels.data) {
    return (
      <LoadError
        error={channels.error}
        onRetry={() => void channels.refetch()}
      />
    )
  }
  if (channels.isPending) return null
  if (list.length === 0) {
    return (
      <p className="text-xs text-muted-foreground">
        {t('digest.noChannels')} <NoChannelsLink />
      </p>
    )
  }
  return (
    <fieldset className="space-y-1">
      <legend className="text-xs font-medium">{t('digest.channels')}</legend>
      {list.map((c) => {
        const on = selected.includes(c.id)
        return (
          <label key={c.id} className="flex items-center gap-2 text-sm">
            <Checkbox
              checked={on}
              onCheckedChange={(v) => {
                const next = v
                  ? [...selected, c.id]
                  : selected.filter((id) => id !== c.id)
                save.mutate({ key: CHANNELS_KEY, value: next })
              }}
            />
            {c.name}
          </label>
        )
      })}
      <Failure error={save.error} />
    </fieldset>
  )
}

function DigestTest() {
  const { t } = useTranslation('certCalendar')
  const test = useTestDigest()
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button
        type="button"
        size="sm"
        variant="outline"
        writeAction
        disabled={test.isPending}
        onClick={() => {
          test.mutate()
        }}
      >
        {t('digest.test')}
      </Button>
      {test.isSuccess ? (
        <span role="status" className="text-xs text-muted-foreground">
          {t('digest.tested', {
            sent: test.data.sent,
            failed: test.data.failed.length,
          })}
        </span>
      ) : null}
      {test.isError ? (
        <span role="alert" className="text-xs text-tone-danger">
          {test.error.message}
        </span>
      ) : null}
    </div>
  )
}

export function CertCalendarCard() {
  const { t } = useTranslation('certCalendar')
  const { data } = useRuntimeSettings(ALL_KEYS)
  const save = useSetRuntimeSetting()
  const byKey = new Map((data?.settings ?? []).map((s) => [s.key, s.value]))
  const alarms = (byKey.get(ALARM_KEY) as string[] | undefined) ?? []
  const enabled = byKey.get(ENABLED_KEY) === true
  const channels = (byKey.get(CHANNELS_KEY) as string[] | undefined) ?? []

  return (
    <section
      aria-label={t('title')}
      className="space-y-4 rounded-lg border border-border bg-card px-4 py-3 lg:col-span-2"
    >
      <h2 className="flex items-center gap-2 text-sm font-semibold">
        <CalendarClockGlassIcon size="1.1em" className="text-tone-info" />
        {t('title')}
      </h2>
      <div className="grid gap-6 lg:grid-cols-2">
        <div className="space-y-3">
          <h3 className="text-xs font-medium text-muted-foreground">
            {t('feed.heading')}
          </h3>
          <NewFeed />
          <TokenList />
          {data ? <AlarmDays key={alarms.join(',')} value={alarms} /> : null}
        </div>
        <div className="space-y-3">
          <h3 className="text-xs font-medium text-muted-foreground">
            {t('digest.heading')}
          </h3>
          <label className="flex items-center gap-2 text-sm">
            <Switch
              checked={enabled}
              onCheckedChange={(v) => {
                save.mutate({ key: ENABLED_KEY, value: v })
              }}
            />
            {t('digest.enabled')}
          </label>
          <Failure error={save.error} />
          <RuntimeNumberSettings keys={DIGEST_NUMBER_KEYS} />
          <DigestChannels selected={channels} />
          <DigestTest />
        </div>
      </div>
    </section>
  )
}

// ref: 25e0c0901640
