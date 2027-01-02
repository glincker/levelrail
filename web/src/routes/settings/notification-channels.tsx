import { createFileRoute } from '@tanstack/react-router'
import { useSuspenseQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ActivityGlassIcon, WebhookGlassIcon } from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Badge } from '@/components/ui/badge'
import { Banner } from '@/components/ui/banner'
import { notificationChannelListQueryOptions } from '../../queries/notificationChannels'
import { NotificationChannelTable } from '../../components/NotificationChannelTable'
import { CreateNotificationChannelDialog } from '../../components/CreateNotificationChannelDialog'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { SetupStepHint } from '@/components/getStarted/SetupStepHint'
import { NotifyPrefsCard } from '../../components/NotifyPrefsCard'
import { HeartbeatCard } from '../../components/settings/HeartbeatCard'
import { DeliveryCard } from '../../components/attention/DeliveryCard'
import { NoticeChannelsCard } from '../../components/NoticeChannelsCard'
import { showHeartbeat } from '../../lib/settingsPageState'
import { SettingsPageTitle } from '../../components/settings/SettingsPageTitle'
import { SettingsPanelGrid } from '../../components/settingsKit/settingsPage'
import { SettingsSection } from '../../components/settingsKit/SettingsSection'

// Account-level, mirroring routes/settings/backup-targets.tsx: connect
// once here, apps attach a channel by ID instead of retyping a URL.
export const Route = createFileRoute('/settings/notification-channels')({
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(notificationChannelListQueryOptions()),
  component: NotificationChannelsPage,
  pendingComponent: NotificationChannelsPending,
})

function NotificationChannelsPage() {
  const { t } = useTranslation([
    'settings',
    'settingsSections',
    'outages',
    'updates',
  ])
  const { data: channels } = useSuspenseQuery(
    notificationChannelListQueryOptions(),
  )
  const enabled = channels.filter((c) => c.enabled).length
  const disabled = channels.length - enabled

  let banner = null
  if (channels.length === 0) {
    banner = (
      <Banner variant="warning" title={t('channelsPage.banner.none')}>
        {t('channelsPage.banner.noneBody')}
      </Banner>
    )
  } else if (enabled === 0) {
    banner = (
      <Banner variant="warning" title={t('channelsPage.banner.allOff')}>
        {t('channelsPage.banner.allOffBody', { count: disabled })}
      </Banner>
    )
  }

  return (
    <PageTemplate
      icon={<WebhookGlassIcon size="1.4em" />}
      eyebrow={t('channelsPage.eyebrow')}
      title={t('channelsPage.title')}
      description={t('channelsPage.description')}
      helpPath="/email-notifications"
      helpLabel={t('channelsPage.help')}
      status={
        <Badge variant={enabled > 0 ? 'success' : 'muted'}>
          {t('channelsPage.enabledCount', { count: enabled })}
        </Badge>
      }
      banners={banner}
    >
      <div className="space-y-3">
        <SetupStepHint step="notifications" />
        <SettingsPanelGrid>
          <SettingsSection
            id="channels"
            className="@4xl:col-span-2"
            icon={<WebhookGlassIcon className="size-4" />}
            title={t('notificationsPage.sections.channels.title', {
              ns: 'settingsSections',
            })}
            description={t('notificationsPage.sections.channels.summary', {
              ns: 'settingsSections',
              count: channels.length,
              enabled,
            })}
            actions={<CreateNotificationChannelDialog />}
          >
            <NotificationChannelTable channels={channels} />
          </SettingsSection>
          <NotifyPrefsCard />
          <DeliveryCard />
          <NoticeChannelsCard
            settingKey="outage.notify_channels"
            title={t('notify.title', { ns: 'outages' })}
            description={t('notify.description', { ns: 'outages' })}
            noChannels={t('notify.noChannels', { ns: 'outages' })}
          />
          <NoticeChannelsCard
            settingKey="updates.release_notify_channels"
            title={t('releaseNotify.title', { ns: 'updates' })}
            description={t('releaseNotify.description', { ns: 'updates' })}
            noChannels={t('releaseNotify.noChannels', { ns: 'updates' })}
          />
          {showHeartbeat(channels.length) ? (
            <SettingsSection
              id="heartbeat"
              icon={<ActivityGlassIcon className="size-4" />}
              title={t('heartbeat.title')}
              info={t('heartbeat.description')}
              description={t('notificationsPage.sections.heartbeat.summary', {
                ns: 'settingsSections',
              })}
              className="@4xl:col-span-2"
            >
              <HeartbeatCard />
            </SettingsSection>
          ) : null}
        </SettingsPanelGrid>
      </div>
    </PageTemplate>
  )
}

// Route-level fallback for the loader's pending phase, matching
// NotificationChannelTable's own 5-column shape so the skeleton doesn't
// jump when real rows swap in.
function NotificationChannelsPending() {
  return (
    <div className="space-y-6">
      <SettingsPageTitle id="notification-channels" />
      <TableSkeleton columnCount={5} />
    </div>
  )
}
