import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAlertRoutePreview } from '../../queries/alertRoutes'
import { useAppListOptional } from '../../queries/apps'
import {
  ALERT_ROUTE_KINDS,
  ROUTE_SEVERITIES,
  type AlertRoutePreviewEntry,
  type AlertRoutePreviewParams,
} from '../../types/alertRoutes'
import type { NotificationChannel } from '../../types/notificationChannel'
import { RouteSelect } from './RouteSelect'

const REASONS = [
  'route',
  'default',
  'channel_disabled',
  'channel_missing',
  'channel_other_project',
  'duplicate_channel',
] as const

function isReason(v: string): v is (typeof REASONS)[number] {
  return (REASONS as readonly string[]).includes(v)
}

export function AlertRoutePreviewCard({
  channels,
}: {
  channels: NotificationChannel[]
}) {
  const { t } = useTranslation('alertRouting')
  const apps = useAppListOptional()
  const [app, setApp] = useState('')
  const [severity, setSeverity] = useState('critical')
  const [kind, setKind] = useState('')
  const [own, setOwn] = useState('')
  const [asked, setAsked] = useState<AlertRoutePreviewParams | null>(null)
  const preview = useAlertRoutePreview(asked)
  const ownChannel = channels.find((c) => c.id === asked?.rule_channel_id)

  function line(e: AlertRoutePreviewEntry) {
    return (
      <li key={`${e.route_id}-${e.reason}`} className="break-words">
        <span className="font-medium">{e.channel_name || e.channel_id}</span>
        <span className="text-muted-foreground">
          {' '}
          {t('preview.via', { route: e.route_name })}
          {', '}
          {isReason(e.reason) ? t(`reason.${e.reason}`) : e.reason}
        </span>
      </li>
    )
  }

  const data = preview.data
  return (
    <section
      className="space-y-3 rounded-lg border bg-card p-3"
      aria-label={t('preview.title')}
    >
      <h3 className="text-sm font-semibold">{t('preview.title')}</h3>
      <form
        className="grid items-end gap-3 sm:grid-cols-2 lg:grid-cols-5"
        onSubmit={(e) => {
          e.preventDefault()
          setAsked({ app, severity, kind, rule_channel_id: own })
        }}
      >
        <RouteSelect
          label={t('match.app')}
          value={app}
          onChange={setApp}
          empty={t('preview.noApp')}
          options={(apps.data ?? []).map((a) => ({
            value: a.name,
            label: a.name,
          }))}
        />
        <RouteSelect
          label={t('match.severity')}
          value={severity}
          onChange={setSeverity}
          options={ROUTE_SEVERITIES.map((s) => ({
            value: s,
            label: t(`severity.${s}`),
          }))}
        />
        <RouteSelect
          label={t('match.kind')}
          value={kind}
          onChange={setKind}
          empty={t('any')}
          options={ALERT_ROUTE_KINDS.map((k) => ({ value: k, label: k }))}
        />
        <RouteSelect
          label={t('preview.ownChannel')}
          value={own}
          onChange={setOwn}
          empty={t('preview.noOwnChannel')}
          options={channels.map((c) => ({ value: c.id, label: c.name }))}
        />
        <Button type="submit" size="sm" disabled={preview.isFetching}>
          {t('preview.run')}
        </Button>
      </form>
      <p className="text-xs text-muted-foreground">{t('preview.hint')}</p>
      <div aria-live="polite" className="space-y-2 text-sm">
        {preview.error && (
          <p role="alert" className="text-destructive">
            {preview.error.message}
          </p>
        )}
        {data && !preview.error && (
          <>
            {ownChannel && !ownChannel.enabled ? (
              <p>{t('preview.ownDisabled', { name: ownChannel.name })}</p>
            ) : (
              <>
                {ownChannel && (
                  <p>{t('preview.ownReceives', { name: ownChannel.name })}</p>
                )}
                {data.inbox_only && <p>{t('preview.inboxOnly')}</p>}
                {data.deliver.length > 0 && (
                  <div>
                    <p className="font-medium">{t('preview.deliver')}</p>
                    <ul className="list-disc pl-5">{data.deliver.map(line)}</ul>
                  </div>
                )}
                {data.skipped.length > 0 && (
                  <div>
                    <p className="font-medium">{t('preview.skipped')}</p>
                    <ul className="list-disc pl-5">{data.skipped.map(line)}</ul>
                  </div>
                )}
              </>
            )}
          </>
        )}
      </div>
    </section>
  )
}

// ref: db63582aa62f
