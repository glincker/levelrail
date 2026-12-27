import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { NativeSelect } from '@/components/ui/native-select'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '../../hooks/useAbilities'
import { defaultAlertKeys, useDefaultAlerts } from '../../queries/alertDefaults'
import { useAlertRoutePreview } from '../../queries/alertRoutes'
import { useCreateAlertRule } from '../../queries/alerts'
import { useAppListOptional } from '../../queries/apps'
import { useNotificationChannelsOptional } from '../../queries/notificationChannels'
import type { Monitor } from '../../types/monitor'

// Warns while a down monitor would reach no channel; hidden whenever that cannot be proven.
export function MonitorAlertNotice({ monitors }: { monitors: Monitor[] }) {
  const { can } = useAbilities()
  if (monitors.length === 0 || !can('write')) return null
  return <Notice />
}

function Notice() {
  const { data: defaults } = useDefaultAlerts()
  const list = Array.isArray(defaults) ? defaults : undefined
  const rule = list?.find((d) => d.kind === 'monitor_down')
  const uncovered =
    list !== undefined && (!rule || rule.kind_notified === false)
  // A catch-all alert route can deliver a rule that has no channel of its own.
  const preview = useAlertRoutePreview(
    uncovered && rule?.kind_enabled
      ? { kind: 'monitor_down', severity: 'critical' }
      : null,
  )
  if (!uncovered) return null
  if (rule?.kind_enabled && preview.data?.inbox_only !== true) return null
  return <AlertMe />
}

function AlertMe() {
  const { t } = useTranslation('monitors')
  const queryClient = useQueryClient()
  const { data: channels } = useNotificationChannelsOptional()
  const { data: apps } = useAppListOptional()
  const app = apps?.[0]?.name ?? ''
  const create = useCreateAlertRule(app)
  const [picked, setPicked] = useState('')
  if (!Array.isArray(channels) || !Array.isArray(apps)) return null
  // A project channel is refused on an app outside its project.
  const usable = channels.filter((c) => c.enabled && !c.project_id)
  const channelID = picked || (usable[0]?.id ?? '')

  return (
    <div
      role="status"
      className="space-y-2 rounded-lg border border-border bg-card p-3 text-sm"
    >
      <p>{t('alertNotice.body')}</p>
      {usable.length === 0 ? (
        <Link to="/settings/notification-channels" className="underline">
          {t('alertNotice.addChannel')}
        </Link>
      ) : app === '' ? (
        <Link to="/alerts" className="underline">
          {t('alertNotice.openAlerts')}
        </Link>
      ) : (
        <div className="flex flex-wrap items-center gap-2">
          <NativeSelect
            aria-label={t('alertNotice.channel')}
            value={channelID}
            onChange={(e) => {
              setPicked(e.target.value)
            }}
          >
            {usable.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </NativeSelect>
          <Button
            type="button"
            size="sm"
            disabled={create.isPending}
            onClick={() => {
              create.mutate(
                {
                  name: t('alertNotice.ruleName'),
                  kind: 'monitor_down',
                  channel_id: channelID,
                  severity: 'critical',
                  enabled: true,
                },
                {
                  onSuccess: () => {
                    toast.add({
                      title: t('alertNotice.done'),
                      type: 'success',
                    })
                    void queryClient.invalidateQueries({
                      queryKey: defaultAlertKeys.all,
                    })
                  },
                },
              )
            }}
          >
            {t('alertNotice.action')}
          </Button>
        </div>
      )}
      {create.isError ? (
        <p role="alert" className="text-destructive">
          {create.error.message}
        </p>
      ) : null}
    </div>
  )
}

// ref: a19a58ad9975
