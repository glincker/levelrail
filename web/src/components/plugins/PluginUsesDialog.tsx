import { lazy, Suspense, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { useSetDnsProviderPlugin } from '../../queries/pluginDns'
import {
  usePluginUses,
  useStopPlugin,
  type PluginStopAction,
  type PluginUseChannel,
  type PluginUses,
} from '../../queries/pluginUses'
import { useNotificationChannelsOptional } from '../../queries/notificationChannels'
import { formatDateTime } from '../../lib/formatDate'

const ChannelReplacePanel = lazy(() =>
  import('../notifications/ChannelReplacePanel').then((m) => ({
    default: m.ChannelReplacePanel,
  })),
)

function ChannelUses({
  channel,
  onMove,
}: Readonly<{ channel: PluginUseChannel; onMove?: () => void }>) {
  const { t } = useTranslation('pluginUses')
  const lines = [
    ...channel.rules.map((r) => t('rule', { name: r.name, app: r.app })),
    ...channel.deploy_apps.map((app) => t('deploy', { app })),
    ...channel.routes.map((name) => t('route', { name })),
    ...channel.on_call.map((name) => t('onCall', { name })),
    ...(channel.device_login ? [t('deviceLogin')] : []),
  ]
  return (
    <li className="grid gap-1">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="font-medium break-all">
          {t(channel.enabled ? 'channel' : 'channelOff', {
            name: channel.name,
          })}
        </span>
        {onMove ? (
          <Button type="button" size="sm" variant="outline" onClick={onMove}>
            {t('move')}
          </Button>
        ) : null}
      </div>
      {lines.length > 0 ? (
        <ul className="grid gap-0.5 ps-3 text-muted-foreground">
          {lines.map((line, i) => (
            <li key={`${i}:${line}`} className="break-all">
              {line}
            </li>
          ))}
        </ul>
      ) : null}
      {channel.on_call.length > 0 ? (
        <p className="ps-3 text-muted-foreground">{t('onCallNote')}</p>
      ) : null}
    </li>
  )
}

export function UsesList({
  uses,
  onMove,
  onBuiltinDns,
  dnsPending,
  movable,
}: Readonly<{
  uses: PluginUses
  onMove?: (id: string) => void
  onBuiltinDns?: () => void
  dnsPending?: boolean
  movable?: Set<string>
}>) {
  const { t } = useTranslation('pluginUses')
  return (
    <div className="grid gap-3">
      {uses.not_checked.length > 0 ? (
        <p role="alert" className="font-medium text-destructive">
          {t('notChecked', {
            list: uses.not_checked.map((s) => t(`source.${s}`)).join(', '),
          })}
        </p>
      ) : null}
      {!uses.in_use && uses.not_checked.length === 0 ? (
        <p>{t('none')}</p>
      ) : null}
      {uses.channels.length > 0 ? (
        <ul className="grid gap-2">
          {uses.channels.map((c) => (
            <ChannelUses
              key={c.id}
              channel={c}
              onMove={
                onMove && movable?.has(c.id) ? () => onMove(c.id) : undefined
              }
            />
          ))}
        </ul>
      ) : null}
      {uses.inline_rules.map((r) => (
        <p key={r.id} className="break-all">
          {t('inlineRule', { name: r.name, app: r.app })}
        </p>
      ))}
      {uses.dns_provider ? (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <p>{t('dns')}</p>
          {onBuiltinDns ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={dnsPending}
              onClick={onBuiltinDns}
            >
              {t('useBuiltinDns')}
            </Button>
          ) : null}
        </div>
      ) : null}
      {uses.servers.length > 0 ? (
        <ul className="grid gap-1">
          {uses.servers.map((s) => (
            <li
              key={s.id}
              className="flex flex-wrap items-center justify-between gap-2"
            >
              <span className="break-all">
                {t('server', {
                  name: s.name,
                  status: s.status,
                  at: formatDateTime(s.confirmed_at),
                })}
              </span>
              {s.node_id ? (
                <Link
                  to="/nodes/$id"
                  params={{ id: s.node_id }}
                  className="underline"
                >
                  {t('openServer')}
                </Link>
              ) : (
                <Link to="/nodes" className="underline">
                  {t('openServers')}
                </Link>
              )}
            </li>
          ))}
        </ul>
      ) : null}
      {uses.panels.length > 0 ? (
        <p className="text-muted-foreground">
          {t('panels', { list: uses.panels.join(', ') })}
        </p>
      ) : null}
    </div>
  )
}

// The list for a confirm that lives elsewhere. A failed read never reads as unused.
export function PluginUsesSummary({
  uses,
  error,
  onRetry,
}: Readonly<{
  uses?: PluginUses
  error: Error | null
  onRetry: () => void
}>) {
  const { t } = useTranslation('pluginUses')
  if (error) {
    return (
      <div role="alert" className="grid gap-2 text-sm text-destructive">
        <p className="break-words">
          {t('unreadable')} {error.message}
        </p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="justify-self-start"
          onClick={onRetry}
        >
          {t('retry')}
        </Button>
      </div>
    )
  }
  if (!uses) return <p className="text-sm">{t('loading')}</p>
  return (
    <div className="max-h-60 overflow-y-auto text-sm">
      <UsesList uses={uses} />
    </div>
  )
}

export function PluginUsesDialog({
  name,
  action,
  onClose,
}: Readonly<{
  name: string
  action: PluginStopAction
  onClose: () => void
}>) {
  const { t } = useTranslation('pluginUses')
  const uses = usePluginUses(name)
  const stop = useStopPlugin(name, action)
  const dns = useSetDnsProviderPlugin()
  const channels = useNotificationChannelsOptional()
  const [moving, setMoving] = useState<string | null>(null)
  const channel = (channels.data ?? []).find((c) => c.id === moving)
  const error = uses.error ?? stop.error ?? dns.error
  const data = uses.data
  const blocked = data ? data.in_use || data.not_checked.length > 0 : false

  if (channel) {
    return (
      <Suspense fallback={null}>
        <ChannelReplacePanel
          channel={channel}
          onClose={() => {
            setMoving(null)
            void uses.refetch()
          }}
        />
      </Suspense>
    )
  }

  function confirm() {
    if (!data) return
    stop.mutate(data.fingerprint, {
      onSuccess: () => {
        toast.add({ type: 'success', title: t(`done.${action}`, { name }) })
        onClose()
      },
      // A 409 means the list changed, so show the new one.
      onError: () => void uses.refetch(),
    })
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t(`title.${action}`, { name })}
      subtitle={t(`subtitle.${action}`)}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('cancel')}
          </Button>
          <Button
            type="button"
            variant={action === 'remove' ? 'destructive' : 'default'}
            disabled={!data || uses.isFetching || stop.isPending}
            onClick={confirm}
          >
            {t(blocked ? `anyway.${action}` : `confirm.${action}`)}
          </Button>
        </>
      }
    >
      <div className="grid gap-3 text-sm">
        {uses.isPending ? <p>{t('loading')}</p> : null}
        {error ? (
          <p role="alert" className="break-words text-destructive">
            {uses.error ? `${t('unreadable')} ` : null}
            {error.message}
          </p>
        ) : null}
        {data ? (
          <UsesList
            uses={data}
            movable={new Set((channels.data ?? []).map((c) => c.id))}
            onMove={setMoving}
            dnsPending={dns.isPending}
            onBuiltinDns={() =>
              dns.mutate('', { onSuccess: () => void uses.refetch() })
            }
          />
        ) : null}
      </div>
    </ModalShell>
  )
}

// ref: 05d6e82fe7ad
