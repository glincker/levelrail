import { LoadError } from '@/components/LoadError'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { BellRingGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { SettingsSection } from '@/components/settingsKit/SettingsSection'
import {
  attentionDeliveryQueryOptions,
  useSaveAttentionDelivery,
} from '@/queries/attentionDelivery'
import { notificationChannelListQueryOptions } from '@/queries/notificationChannels'
import { NoChannelsLink } from '../NoChannelsLink'

const LEVELS = ['critical', 'warning', 'info'] as const

/** Who is told when a server warning opens and clears. Only root can read it, so others see nothing. */
export function DeliveryCard() {
  const { t } = useTranslation('attention')
  const delivery = useQuery(attentionDeliveryQueryOptions())
  const { data } = delivery
  const channelList = useQuery(notificationChannelListQueryOptions())
  const channels = channelList.data
  const save = useSaveAttentionDelivery()
  const failed = [delivery, channelList].find((q) => q.isError && !q.data)
  if (failed) {
    return (
      <LoadError error={failed.error} onRetry={() => void failed.refetch()} />
    )
  }
  if (!data) return null
  // Project channels never receive server warnings.
  const serverWide = (channels ?? []).filter(
    (c) => !(c as { project_id?: string }).project_id,
  )
  const toggleChannel = (id: string) =>
    save.mutate({
      channel_ids: data.channel_ids.includes(id)
        ? data.channel_ids.filter((c) => c !== id)
        : [...data.channel_ids, id],
    })

  return (
    <SettingsSection
      id="server-warnings"
      className="@4xl:col-span-2"
      icon={<BellRingGlassIcon className="size-4" />}
      title={t('delivery.title')}
      description={t('delivery.description')}
    >
      <div className="space-y-3 text-sm">
        <label className="flex items-center gap-2">
          <input
            type="checkbox"
            checked={data.enabled}
            disabled={save.isPending}
            onChange={() => save.mutate({ enabled: !data.enabled })}
          />
          {t('delivery.enabled')}
        </label>
        <label className="flex items-center gap-2">
          <input
            type="checkbox"
            checked={data.push}
            disabled={save.isPending}
            onChange={() => save.mutate({ push: !data.push })}
          />
          {t('delivery.push')}
        </label>
        <div
          role="group"
          aria-label={t('delivery.floor')}
          className="flex flex-wrap items-center gap-2"
        >
          <span>{t('delivery.floor')}</span>
          {LEVELS.map((level) => (
            <Button
              key={level}
              size="sm"
              variant={data.min_severity === level ? 'default' : 'outline'}
              aria-pressed={data.min_severity === level}
              disabled={save.isPending}
              onClick={() => save.mutate({ min_severity: level })}
            >
              {t(`delivery.level.${level}`)}
            </Button>
          ))}
        </div>
        <fieldset className="space-y-1">
          <legend>{t('delivery.channels')}</legend>
          {serverWide.length === 0 ? (
            <p className="text-muted-foreground">
              {t('delivery.noChannels')} <NoChannelsLink />
            </p>
          ) : (
            serverWide.map((c) => (
              <label key={c.id} className="flex items-center gap-2">
                <input
                  type="checkbox"
                  checked={data.channel_ids.includes(c.id)}
                  disabled={save.isPending}
                  onChange={() => toggleChannel(c.id)}
                />
                {c.name}
              </label>
            ))
          )}
        </fieldset>
        {data.unrouted_channel_ids?.length ? (
          <p role="status" className="text-tone-warning">
            {t('delivery.unrouted')}
          </p>
        ) : null}
        {save.error ? (
          <p role="alert" className="text-destructive">
            {save.error.message}
          </p>
        ) : null}
      </div>
    </SettingsSection>
  )
}

// ref: 7a8adebdbdf9
