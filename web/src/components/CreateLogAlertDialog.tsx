import { useState } from 'react'
import { rememberChoice, useDefaultChoice } from '../hooks/useDefaultChoice'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { Checkbox } from '@/components/ui/checkbox'
import { PresetCards } from './schedule/PresetCards'
import { RecommendFirstShell } from './schedule/RecommendFirstShell'
import { useIsRoot } from '../hooks/useIsRoot'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { LOG_ALERT_PRESETS, matchLogAlertPreset } from '../lib/logAlertPresets'
import { useCreateAlertRule } from '../queries/alerts'
import { usePreviewLogAlert } from '../queries/logAlerts'
import { useCreateAlertRuleAcross } from '../queries/logSearchAll'
import { useNotificationChannelsOptional } from '../queries/notificationChannels'
import type { CreateAlertRuleRequest, LogRuleConfig } from '../types/alerts'

// Picking no channel is a choice, so the default does not fill it back in.
const NO_CHANNEL = 'none'

export interface LogAlertDefaults {
  name?: string
  query?: string
  regex?: string
  level?: string
  fields?: string[]
}

const WINDOWS = [
  { value: '300', label: '5m' },
  { value: '900', label: '15m' },
  { value: '3600', label: '1h' },
]
const COOLDOWNS = [
  { value: '0', label: 'off' },
  { value: '900', label: '15m' },
  { value: '3600', label: '1h' },
]

// Creates a log_pattern or log_level_rate rule from the current search or
// from one error signature ("alert when this matches more than N times in
// 5 minutes"). Evaluated server-side from the node-local log store.
export function CreateLogAlertDialog({
  appName = '',
  apps,
  open,
  onOpenChange,
  defaults,
}: {
  appName?: string
  // Set for a cross-app search: the same rule is created on each picked app.
  apps?: string[]
  open: boolean
  onOpenChange: (open: boolean) => void
  defaults: LogAlertDefaults
}) {
  const t = useUntypedNamespaceT('observability')
  const tx = useUntypedNamespaceT('connectSetup')
  const create = useCreateAlertRule(appName)
  const across = useCreateAlertRuleAcross()
  const ta = useUntypedNamespaceT('logSearchAll')
  const preview = usePreviewLogAlert()
  const isRoot = useIsRoot()
  const [picked, setPicked] = useState<string[]>(apps ?? [])
  const channels = useNotificationChannelsOptional()
  const [mode, setMode] = useState<'count' | 'rate'>('count')
  const [name, setName] = useState(defaults.name ?? '')
  const [count, setCount] = useState('10')
  const [perMinute, setPerMinute] = useState('5')
  const [windowSeconds, setWindowSeconds] = useState('300')
  const [cooldown, setCooldown] = useState('900')
  const [channelId, setChannelId] = useState('')
  const [advancedOpen, setAdvancedOpen] = useState(false)
  useDefaultChoice(
    'logAlertChannel',
    Array.isArray(channels.data) ? channels.data : [],
    channelId,
    setChannelId,
    open,
  )

  const threshold = Number(mode === 'count' ? count : perMinute)
  const valid =
    name.trim() !== '' &&
    Number.isFinite(threshold) &&
    threshold > 0 &&
    (!apps || picked.length > 0)

  // The card is derived from the fields, so editing them in Customize deselects it.
  const preset = matchLogAlertPreset({
    mode,
    threshold,
    windowSeconds: Number(windowSeconds),
    cooldownSeconds: Number(cooldown),
  })

  function choosePreset(id: string) {
    const p = LOG_ALERT_PRESETS.find((x) => x.id === id)
    if (!p) return
    setMode(p.mode)
    if (p.mode === 'count') {
      setCount(String(p.threshold))
    } else {
      setPerMinute(String(p.threshold))
    }
    setWindowSeconds(String(p.windowSeconds))
    setCooldown(String(p.cooldownSeconds))
  }

  function buildRequest(): CreateAlertRuleRequest {
    const rule: LogRuleConfig = {
      query: defaults.query || undefined,
      regex: defaults.regex || undefined,
      level: mode === 'rate' ? (defaults.level ?? 'error') : defaults.level,
      fields: defaults.fields?.length ? defaults.fields : undefined,
      window_seconds: Number(windowSeconds),
      cooldown_seconds: Number(cooldown) || undefined,
    }
    if (mode === 'count') {
      rule.count = threshold
    } else {
      rule.per_minute = threshold
    }
    return {
      name: name.trim(),
      kind: mode === 'count' ? 'log_pattern' : 'log_level_rate',
      log_rule: rule,
      channel_id: channelId && channelId !== NO_CHANNEL ? channelId : undefined,
      enabled: true,
    }
  }

  // The preview route reads a scope, so it names the apps this rule would watch.
  const current = buildRequest()
  const previewRequest: CreateAlertRuleRequest = {
    ...current,
    log_rule: {
      ...current.log_rule,
      sources: ['app'],
      selector: { apps: apps ? picked : [appName] },
    },
  }
  // A result for earlier values would mislead, so it shows only while they match.
  const previewCurrent =
    JSON.stringify(preview.variables) === JSON.stringify(previewRequest)

  function submit() {
    const req = buildRequest()
    if (channelId !== NO_CHANNEL) rememberChoice('logAlertChannel', channelId)
    if (apps) {
      across.mutate(
        { apps: picked, req },
        {
          onSuccess: (out) => {
            // Keep only the failed apps picked, so a retry cannot duplicate rules.
            setPicked(out.failed.map((f) => f.app))
            if (out.failed.length > 0) return
            onOpenChange(false)
            toast.add({
              title: ta('alertCreatedAcross', { count: out.created.length }),
              type: 'success',
            })
          },
        },
      )
      return
    }
    create.mutate(req, {
      onSuccess: () => {
        onOpenChange(false)
        toast.add({
          title: t('explorer.alertCreated', { name: req.name }),
          type: 'success',
        })
      },
    })
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="sm"
      title={t('explorer.alertTitle')}
      subtitle={t('explorer.alertDescription')}
      focusBody
    >
      <div className="grid gap-4">
        <div className="space-y-3">
          <p className="rounded bg-muted px-2 py-1 font-mono text-xs break-words text-muted-foreground">
            {defaults.regex ||
              defaults.query ||
              (defaults.fields ?? []).join(' ') ||
              t('explorer.alertAnyLine', { level: defaults.level ?? 'error' })}
          </p>
          {apps ? (
            <fieldset className="space-y-2 text-sm">
              <legend className="font-medium">{ta('alertApps')}</legend>
              <p className="text-muted-foreground">{ta('alertAppsHint')}</p>
              <div className="flex max-h-32 flex-wrap gap-x-4 gap-y-2 overflow-y-auto py-1">
                {apps.map((app) => (
                  <label key={app} className="inline-flex items-center gap-2">
                    <Checkbox
                      checked={picked.includes(app)}
                      onCheckedChange={(on) => {
                        setPicked((cur) =>
                          on ? [...cur, app] : cur.filter((a) => a !== app),
                        )
                      }}
                    />
                    <span className="break-all">{app}</span>
                  </label>
                ))}
              </div>
            </fieldset>
          ) : null}
          <RecommendFirstShell
            bare
            label={tx('logAlertDialog.alertFormLabel')}
            advancedOpen={advancedOpen}
            onAdvancedChange={setAdvancedOpen}
            advancedLabel={tx('logAlertDialog.advanced')}
            onSubmit={() => undefined}
            recommended={
              <div className="space-y-3">
                <label className="block text-sm">
                  {t('explorer.alertName')}
                  <Input
                    value={name}
                    onChange={(e) => {
                      setName(e.target.value)
                    }}
                    className="mt-1"
                  />
                </label>

                <PresetCards
                  ariaLabel={tx('logAlertDialog.alertPreset')}
                  value={preset ?? ''}
                  onChange={choosePreset}
                  className="grid-cols-1 sm:grid-cols-3 lg:grid-cols-3"
                  cards={LOG_ALERT_PRESETS.map((p) => ({
                    id: p.id,
                    label: tx(`logAlertDialog.presets.${p.id}`),
                    caption: t(
                      p.mode === 'count'
                        ? 'logAlertDialog.presetCaptionCount'
                        : 'logAlertDialog.presetCaptionRate',
                      {
                        n: p.threshold,
                        window: WINDOWS.find(
                          (w) => w.value === String(p.windowSeconds),
                        )?.label,
                      },
                    ),
                  }))}
                />
              </div>
            }
            advanced={
              <div className="space-y-3">
                <div className="flex flex-wrap gap-2">
                  <Select
                    value={mode}
                    onValueChange={(next) => {
                      setMode(next as 'count' | 'rate')
                    }}
                  >
                    <SelectTrigger
                      className="w-44"
                      aria-label={t('explorer.alertMode')}
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="count">
                        {t('explorer.modeCount')}
                      </SelectItem>
                      <SelectItem value="rate">
                        {t('explorer.modeRate')}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  <Input
                    type="number"
                    min={1}
                    value={mode === 'count' ? count : perMinute}
                    onChange={(e) => {
                      if (mode === 'count') {
                        setCount(e.target.value)
                      } else {
                        setPerMinute(e.target.value)
                      }
                    }}
                    className="w-24"
                    aria-label={t('explorer.alertThreshold')}
                  />
                  <Select
                    value={windowSeconds}
                    onValueChange={(v) => {
                      if (v) setWindowSeconds(v)
                    }}
                  >
                    <SelectTrigger
                      className="w-28"
                      aria-label={t('explorer.alertWindow')}
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {WINDOWS.map((w) => (
                        <SelectItem key={w.value} value={w.value}>
                          {t('explorer.inWindow', { window: w.label })}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <div className="flex flex-wrap items-center gap-2 text-sm">
                  <span className="text-muted-foreground">
                    {t('explorer.cooldown')}
                  </span>
                  <Select
                    value={cooldown}
                    onValueChange={(v) => {
                      if (v) setCooldown(v)
                    }}
                  >
                    <SelectTrigger
                      className="w-24"
                      aria-label={t('explorer.cooldown')}
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {COOLDOWNS.map((c) => (
                        <SelectItem key={c.value} value={c.value}>
                          {c.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <Select
                    value={channelId}
                    onValueChange={(v) => {
                      setChannelId(v ?? '')
                    }}
                  >
                    <SelectTrigger
                      className="w-48"
                      aria-label={t('explorer.channel')}
                    >
                      <SelectValue placeholder={t('explorer.channelNone')} />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value={NO_CHANNEL}>
                        {t('explorer.channelNone')}
                      </SelectItem>
                      {(Array.isArray(channels.data) ? channels.data : []).map(
                        (c) => (
                          <SelectItem key={c.id} value={c.id}>
                            {c.name}
                          </SelectItem>
                        ),
                      )}
                    </SelectContent>
                  </Select>
                </div>
              </div>
            }
          />
          {isRoot ? (
            <div aria-live="polite" className="space-y-1 text-sm">
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={
                  !(threshold > 0) ||
                  (apps !== undefined && picked.length === 0) ||
                  preview.isPending
                }
                onClick={() => {
                  preview.mutate(previewRequest)
                }}
              >
                {ta('scoped.preview')}
              </Button>
              {previewCurrent && preview.data ? (
                <>
                  <p>
                    {ta('scoped.result', {
                      matched: preview.data.matched,
                      fires: preview.data.fires,
                    })}
                  </p>
                  {preview.data.partial ? (
                    <p className="text-muted-foreground">
                      {ta('scoped.partial')}
                    </p>
                  ) : null}
                </>
              ) : null}
              {previewCurrent && preview.error ? (
                <p role="alert" className="text-destructive">
                  {preview.error.message}
                </p>
              ) : null}
            </div>
          ) : null}
          {create.error ? (
            <p role="alert" className="text-sm text-destructive">
              {create.error.message}
            </p>
          ) : null}
          {across.error ? (
            <p role="alert" className="text-sm text-destructive">
              {across.error.message}
            </p>
          ) : null}
          {across.data && across.data.failed.length > 0 ? (
            <div role="alert" className="text-sm text-destructive">
              <p>
                {ta('alertPartial', {
                  created: across.data.created.length,
                  failed: across.data.failed.length,
                })}
              </p>
              <ul>
                {across.data.failed.map((f) => (
                  <li key={f.app} className="break-words">
                    {f.app}: {f.message}
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
        </div>
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              onOpenChange(false)
            }}
          >
            {t('explorer.cancel')}
          </Button>
          <Button
            type="button"
            disabled={!valid || create.isPending || across.isPending}
            onClick={submit}
          >
            {t('explorer.createAlert')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
