import { useState } from 'react'
import { BellGlassIcon } from '@thesvg/ui-react'
import { Button } from '../ui/button'
import { Card } from '../ui/card'
import { Checkbox } from '../ui/checkbox'
import { Input } from '../ui/input'
import { NativeSelect } from '../ui/native-select'
import { toast } from '../ui/toast'
import { ModalFooter, ModalShell } from '../ui/modal-shell'
import { SavedRemoveConfirm, type SavedItem } from '../SavedRemoveConfirm'
import { LogRuleCondition } from '../LogRuleCondition'
import {
  useCreateLogAlert,
  useDeleteLogAlert,
  useLogAlerts,
  usePreviewLogAlert,
} from '../../queries/logAlerts'
import { useNotificationChannelsOptional } from '../../queries/notificationChannels'
import type { CreateAlertRuleRequest, LogSelector } from '../../types/alerts'
import { defaultChoiceOf, rememberChoice } from '../../hooks/useDefaultChoice'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'

const SOURCES = ['app', 'node', 'hub', 'syslog'] as const
const SCOPES = ['all', 'app', 'project', 'tag', 'server', 'device'] as const
type Scope = (typeof SCOPES)[number]
const WINDOWS = [
  { value: '300', label: '5m' },
  { value: '900', label: '15m' },
  { value: '3600', label: '1h' },
]

function selector(scope: Scope, value: string): LogSelector | undefined {
  const list = value
    .split(',')
    .map((v) => v.trim())
    .filter(Boolean)
  if (scope === 'all' || list.length === 0) return undefined
  if (scope === 'app') return { apps: list }
  if (scope === 'project') return { project: list[0] }
  if (scope === 'tag') return { tag: list[0] }
  if (scope === 'server') return { servers: list }
  return { devices: list }
}

function ScopedAlertDialog({
  query,
  level,
  source,
  onClose,
}: {
  query: string
  level: string
  source: string
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('logSearchAll')
  const create = useCreateLogAlert()
  const preview = usePreviewLogAlert()
  const channels = useNotificationChannelsOptional()
  const [name, setName] = useState(query)
  const [sources, setSources] = useState<string[]>([source])
  const [scope, setScope] = useState<Scope>('all')
  const [value, setValue] = useState('')
  const [count, setCount] = useState('10')
  const [windowSeconds, setWindowSeconds] = useState('300')
  // Unset follows the default; '' is an explicit "no channel".
  const [picked, setChannelId] = useState<string>()
  const channelList = Array.isArray(channels.data) ? channels.data : []
  const channelId =
    picked ?? defaultChoiceOf('scopedLogAlert', channelList) ?? ''

  const valid =
    name.trim() !== '' &&
    Number(count) > 0 &&
    sources.length > 0 &&
    (scope === 'all' || value.trim() !== '')

  const request = (): CreateAlertRuleRequest => ({
    name: name.trim(),
    kind: 'log_pattern',
    log_rule: {
      query: query || undefined,
      level: level || undefined,
      count: Number(count),
      window_seconds: Number(windowSeconds),
      sources,
      selector: selector(scope, value),
    },
    channel_id: channelId || undefined,
    enabled: true,
  })
  const error = create.error ?? preview.error

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('scoped.open')}
      subtitle={t('scoped.hint')}
    >
      <div className="grid gap-3 text-sm">
        <label className="block">
          {t('scoped.name')}
          <Input
            className="mt-1"
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
        </label>
        <fieldset className="flex flex-wrap gap-4">
          <legend className="mb-1">{t('scoped.sources')}</legend>
          {SOURCES.map((s) => (
            <label key={s} className="inline-flex items-center gap-2">
              <Checkbox
                checked={sources.includes(s)}
                onCheckedChange={(on) =>
                  setSources((cur) =>
                    on ? [...cur, s] : cur.filter((x) => x !== s),
                  )
                }
              />
              {t(`source.${s}`)}
            </label>
          ))}
        </fieldset>
        <div className="flex flex-wrap gap-2">
          <NativeSelect
            aria-label={t('scoped.watch')}
            value={scope}
            onChange={(e) => setScope(e.target.value as Scope)}
          >
            {SCOPES.map((s) => (
              <option key={s} value={s}>
                {t(`scoped.${s}`)}
              </option>
            ))}
          </NativeSelect>
          {scope === 'all' ? null : (
            <Input
              className="max-w-xs"
              aria-label={t('scoped.value')}
              placeholder={t('scoped.value')}
              value={value}
              onChange={(e) => setValue(e.target.value)}
            />
          )}
        </div>
        <div className="flex flex-wrap items-end gap-2">
          <label className="block">
            {t('scoped.count')}
            <Input
              className="mt-1 w-28"
              type="number"
              min={1}
              value={count}
              onChange={(e) => setCount(e.target.value)}
            />
          </label>
          <NativeSelect
            aria-label={t('scoped.window')}
            value={windowSeconds}
            onChange={(e) => setWindowSeconds(e.target.value)}
          >
            {WINDOWS.map((w) => (
              <option key={w.value} value={w.value}>
                {w.label}
              </option>
            ))}
          </NativeSelect>
          <NativeSelect
            aria-label={t('scoped.channel')}
            value={channelId}
            onChange={(e) => setChannelId(e.target.value)}
          >
            <option value="">{t('scoped.noChannel')}</option>
            {channelList.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </NativeSelect>
        </div>
        {preview.data ? (
          <div aria-live="polite" className="space-y-1">
            <p>
              {t('scoped.result', {
                matched: preview.data.matched,
                fires: preview.data.fires,
              })}
            </p>
            <ul className="text-muted-foreground">
              {preview.data.sources.map((s) => (
                <li key={s.source}>{t('scoped.sourceLine', s)}</li>
              ))}
            </ul>
            {preview.data.silent.length > 0 ? (
              <p className="break-words text-muted-foreground">
                {t('scoped.silent', { names: preview.data.silent.join(', ') })}
              </p>
            ) : null}
            {preview.data.partial ? <p>{t('scoped.partial')}</p> : null}
            {preview.data.samples.length > 0 ? (
              <pre className="max-h-32 overflow-auto rounded bg-muted p-2 font-mono text-xs">
                {preview.data.samples.join('\n')}
              </pre>
            ) : null}
          </div>
        ) : null}
        {error ? (
          <p role="alert" className="text-destructive">
            {error.message}
          </p>
        ) : null}
      </div>
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('scoped.cancel')}
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={!valid || preview.isPending}
          onClick={() => preview.mutate(request())}
        >
          {t('scoped.preview')}
        </Button>
        <Button
          type="button"
          disabled={!valid || create.isPending}
          onClick={() =>
            create.mutate(request(), {
              onSuccess: () => {
                rememberChoice('scopedLogAlert', channelId)
                toast.add({ title: t('scoped.created'), type: 'success' })
                onClose()
              },
            })
          }
        >
          {t('scoped.create')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

/** Root only: rules that watch apps, servers, hub activity and syslog. */
export function ScopedAlerts({
  query,
  level,
  source,
}: {
  query: string
  level: string
  source: string
}) {
  const t = useUntypedNamespaceT('logSearchAll')
  const rules = useLogAlerts()
  const del = useDeleteLogAlert()
  const [open, setOpen] = useState(false)
  const [doomed, setDoomed] = useState<SavedItem | null>(null)
  if (!Array.isArray(rules.data)) return null

  return (
    <Card className="gap-2 px-(--card-spacing)">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-semibold">{t('scoped.title')}</h2>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={!query && !level}
          onClick={() => setOpen(true)}
        >
          <BellGlassIcon className="size-4" />
          {t('scoped.open')}
        </Button>
      </div>
      {rules.data.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('scoped.empty')}</p>
      ) : (
        <ul className="divide-y divide-border/50 text-sm">
          {rules.data.map((r) => (
            <li
              key={r.id}
              className="flex flex-wrap items-center justify-between gap-2 py-1.5"
            >
              <span className="min-w-0 break-words">
                <span className="font-medium">{r.name}</span>{' '}
                <span className="text-muted-foreground">
                  <LogRuleCondition rule={r} />{' '}
                  {(r.log_rule?.sources ?? []).join(', ')}
                </span>
              </span>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                aria-label={t('scoped.deleteRule', { name: r.name })}
                onClick={() => setDoomed({ id: r.id, name: r.name })}
              >
                {t('scoped.delete')}
              </Button>
            </li>
          ))}
        </ul>
      )}
      {open ? (
        <ScopedAlertDialog
          query={query}
          level={level}
          source={source}
          onClose={() => setOpen(false)}
        />
      ) : null}
      <SavedRemoveConfirm
        item={doomed}
        pending={del.isPending}
        error={del.error?.message}
        onCancel={() => {
          setDoomed(null)
          del.reset()
        }}
        onConfirm={(id) => del.mutate(id, { onSuccess: () => setDoomed(null) })}
      />
    </Card>
  )
}

// ref: 3a11fce7f170
