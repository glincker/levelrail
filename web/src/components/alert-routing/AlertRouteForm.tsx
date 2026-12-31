import { LoadError } from '@/components/LoadError'
import { useId, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { useSaveAlertRoute } from '../../queries/alertRoutes'
import { useAppListOptional } from '../../queries/apps'
import { useProjectListOptional } from '../../queries/projects'
import { teamListQueryOptions } from '../../queries/teams'
import {
  ALERT_ROUTE_KINDS,
  ROUTE_SEVERITIES,
  type AlertRoute,
} from '../../types/alertRoutes'
import type { NotificationChannel } from '../../types/notificationChannel'
import { RouteSelect } from './RouteSelect'

function Check({
  checked,
  onChange,
  children,
}: {
  checked: boolean
  onChange: (v: boolean) => void
  children: ReactNode
}) {
  return (
    <label className="flex items-center gap-2 text-sm">
      <Checkbox
        checked={checked}
        onCheckedChange={(v) => {
          onChange(v === true)
        }}
      />
      {children}
    </label>
  )
}

export function AlertRouteForm({
  route,
  nextPosition,
  channels,
  onDone,
}: {
  route?: AlertRoute
  nextPosition: number
  channels: NotificationChannel[]
  onDone: () => void
}) {
  const { t } = useTranslation('alertRouting')
  const nameId = useId()
  const save = useSaveAlertRoute()
  const apps = useAppListOptional()
  const projects = useProjectListOptional()
  const teams = useQuery({ ...teamListQueryOptions(), retry: false })
  const [name, setName] = useState(route?.name ?? '')
  const [app, setApp] = useState(route?.app ?? '')
  const [projectId, setProjectId] = useState(route?.project_id ?? '')
  // The server pins an app route to the app's team, so it is not a user choice.
  const [teamId, setTeamId] = useState(route?.app ? '' : (route?.team_id ?? ''))
  const [severity, setSeverity] = useState(route?.severity ?? '')
  const [kind, setKind] = useState(route?.kind ?? '')
  const [channelId, setChannelId] = useState(route?.channel_id ?? '')
  const [isDefault, setDefault] = useState(route?.default ?? false)
  const [cont, setCont] = useState(route?.continue ?? false)
  const [enabled, setEnabled] = useState(route?.enabled ?? true)

  const failedList = [apps, projects, teams].find((q) => q.isError && !q.data)

  const channel =
    channelId || (channels.find((c) => c.enabled) ?? channels[0])?.id || ''
  const channelName = channels.find((c) => c.id === channel)?.name ?? ''
  const matched = [app, severity, kind].filter(Boolean).join(' ')
  const suggested = isDefault
    ? t('form.defaultName', { channel: channelName })
    : t('form.suggestedName', {
        match: matched || t('any'),
        channel: channelName,
      })

  function submit() {
    save.mutate(
      {
        id: route?.id,
        body: {
          name: (name.trim() || suggested).slice(0, 120),
          position: route?.position ?? nextPosition,
          enabled,
          default: isDefault,
          continue: !isDefault && cont,
          app: isDefault ? '' : app,
          project_id: isDefault ? '' : projectId,
          team_id: isDefault || app ? '' : teamId,
          severity: isDefault ? '' : severity,
          kind: isDefault ? '' : kind,
          channel_id: channel,
        },
      },
      {
        onSuccess: () => {
          toast.add({ title: t('form.saved'), type: 'success' })
          onDone()
        },
      },
    )
  }

  return (
    <form
      className="space-y-3 rounded-lg border bg-card p-3"
      aria-label={route ? t('form.editTitle') : t('form.newTitle')}
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      {failedList ? (
        <LoadError
          error={failedList.error}
          onRetry={() => {
            for (const q of [apps, projects, teams]) {
              if (q.isError) void q.refetch()
            }
          }}
        />
      ) : null}
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <div className="flex min-w-0 flex-col gap-1">
          <label htmlFor={nameId} className="text-xs font-medium">
            {t('form.name')}
          </label>
          <Input
            id={nameId}
            value={name}
            maxLength={120}
            placeholder={suggested}
            onChange={(e) => {
              setName(e.target.value)
            }}
          />
        </div>
        <RouteSelect
          label={t('form.channel')}
          value={channel}
          onChange={setChannelId}
          options={channels.map((c) => ({
            value: c.id,
            label: c.enabled ? c.name : t('disabledName', { name: c.name }),
          }))}
        />
        <RouteSelect
          label={t('match.app')}
          value={isDefault ? '' : app}
          onChange={setApp}
          empty={t('any')}
          disabled={isDefault}
          options={(apps.data ?? []).map((a) => ({
            value: a.name,
            label: a.name,
          }))}
        />
        <RouteSelect
          label={t('match.project')}
          value={isDefault ? '' : projectId}
          onChange={setProjectId}
          empty={t('any')}
          disabled={isDefault}
          options={(projects.data ?? []).map((p) => ({
            value: p.id,
            label: p.name,
          }))}
        />
        <RouteSelect
          label={t('match.team')}
          value={isDefault || app ? '' : teamId}
          onChange={setTeamId}
          empty={app ? t('form.teamFromApp') : t('any')}
          disabled={isDefault || app !== ''}
          options={(teams.data ?? []).map((x) => ({
            value: x.id,
            label: x.name,
          }))}
        />
        <RouteSelect
          label={t('match.severity')}
          value={isDefault ? '' : severity}
          onChange={setSeverity}
          empty={t('any')}
          disabled={isDefault}
          options={ROUTE_SEVERITIES.map((s) => ({
            value: s,
            label: t(`severity.${s}`),
          }))}
        />
        <RouteSelect
          label={t('match.kind')}
          value={isDefault ? '' : kind}
          onChange={setKind}
          empty={t('any')}
          disabled={isDefault}
          options={ALERT_ROUTE_KINDS.map((k) => ({ value: k, label: k }))}
        />
      </div>
      <div className="flex flex-wrap items-center gap-4">
        <Check checked={enabled} onChange={setEnabled}>
          {t('form.enabled')}
        </Check>
        <Check checked={!isDefault && cont} onChange={setCont}>
          {t('form.continue')}
        </Check>
        <Check checked={isDefault} onChange={setDefault}>
          {t('form.default')}
        </Check>
        <div className="ml-auto flex gap-2">
          <Button type="button" size="sm" variant="outline" onClick={onDone}>
            {t('form.cancel')}
          </Button>
          <Button type="submit" size="sm" disabled={save.isPending || !channel}>
            {save.isPending ? t('form.saving') : t('form.save')}
          </Button>
        </div>
      </div>
      {save.error && (
        <p role="alert" className="text-sm text-destructive">
          {save.error.message}
        </p>
      )}
    </form>
  )
}

// ref: 9d46c7818576
