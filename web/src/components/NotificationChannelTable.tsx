import { lazy, Suspense, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  PauseGlassIcon,
  PlayGlassIcon,
  SendGlassIcon,
  WebhookGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '../hooks/useAbilities'
import { BrandTile } from './BrandLogoBadge'
import { SendAlertsHere } from './onboarding/SendAlertsHere'
import { DeleteNotificationChannelDialog } from './DeleteNotificationChannelDialog'
import { EditNotificationChannelDialog } from './EditNotificationChannelDialog'
import { NotificationDeliveryHistoryDialog } from './NotificationDeliveryHistoryDialog'
import { channelKindBrand, channelKindLabel } from './notificationChannelKind'
import {
  useNotificationDeliveries,
  useTestExistingNotificationChannel,
  useUpdateNotificationChannel,
} from '../queries/notificationChannels'
import {
  deliveryOutcome,
  type NotificationChannel,
} from '../types/notificationChannel'
import { formatDateTime } from '@/lib/formatDate'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { ListFilterInput } from './ListFilterInput'
import { useListFilter } from './useListFilter'

const TestChannelsDialog = lazy(
  () => import('./notifications/TestChannelsDialog'),
)

function formatDate(iso: string): string {
  return formatDateTime(new Date(iso))
}

// Same "mask the destination, never print a webhook URL in full" choice
// DeployNotifyTargetsPanel's own maskNotifyUrl already makes.
function maskNotifyUrl(url: string): string {
  try {
    const parsed = new URL(url)
    return `${parsed.host}/••••`
  } catch {
    return url
  }
}

function TestButton({ channel }: { channel: NotificationChannel }) {
  const { t } = useTranslation('settings')
  const { t: tc } = useTranslation('pluginChannels')
  const testChannel = useTestExistingNotificationChannel()
  // The toast disappears, so the outcome also stays beside the button.
  const when = testChannel.submittedAt
    ? formatDate(new Date(testChannel.submittedAt).toISOString())
    : ''
  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={testChannel.isPending}
        onClick={() => {
          testChannel.mutate(channel.id, {
            onSuccess: () => {
              toast.add({
                title: t('channelsPage.table.testOk'),
                type: 'success',
              })
            },
            onError: (error) => {
              toast.add({
                title: t('channelsPage.table.testFailed'),
                description: error.message,
                type: 'error',
              })
            },
          })
        }}
      >
        <SendGlassIcon className="size-5" aria-hidden="true" />
        {testChannel.isPending
          ? t('channelsPage.table.sending')
          : t('channelsPage.table.test')}
      </Button>
      {testChannel.isSuccess ? (
        <p role="status" className="text-xs text-muted-foreground">
          {tc('lastTestOk', { when })}
        </p>
      ) : null}
      {testChannel.isError ? (
        <p
          role="status"
          className="max-w-xs text-xs wrap-anywhere whitespace-normal text-destructive"
        >
          {tc('lastTestFailed', { when, message: testChannel.error.message })}
        </p>
      ) : null}
    </>
  )
}

// The update is a full replace, so every stored field is resent. The masked
// URL and a blank secret both keep what the server already holds.
function PauseButton({ channel }: { channel: NotificationChannel }) {
  const { t } = useTranslation('settings')
  const update = useUpdateNotificationChannel()
  const toggle = () => {
    const enabled = !channel.enabled
    update.mutate(
      {
        id: channel.id,
        req: {
          name: channel.name,
          kind: channel.kind,
          notify_url: channel.notify_url,
          enabled,
          interactive_approvals: channel.interactive_approvals,
          interactive_secret: '',
          notify_device_login: channel.notify_device_login,
          notify_device_login_expired: channel.notify_device_login_expired,
          message_template: channel.message_template ?? '',
          project_id: channel.project_id,
        },
      },
      {
        onSuccess: () => {
          toast.add({
            title: enabled
              ? t('channelsPage.table.resumed', { name: channel.name })
              : t('channelsPage.table.paused', { name: channel.name }),
            type: 'success',
          })
        },
        onError: (error) => {
          toast.add({
            title: t('channelsPage.table.toggleFailed'),
            description: error.message,
            type: 'error',
          })
        },
      },
    )
  }
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      disabled={update.isPending}
      onClick={toggle}
    >
      {channel.enabled ? (
        <PauseGlassIcon className="size-5" aria-hidden="true" />
      ) : (
        <PlayGlassIcon className="size-5" aria-hidden="true" />
      )}
      {channel.enabled
        ? t('channelsPage.table.pause')
        : t('channelsPage.table.resume')}
    </Button>
  )
}

// The badge only counts failures; this says what the newest one was.
function LastFailure({ channelId }: { channelId: string }) {
  const { t } = useTranslation('settings')
  const { data } = useNotificationDeliveries(channelId)
  const failed = data?.find((d) => deliveryOutcome(d) === 'failed')
  if (!failed?.error) return null
  return (
    <p className="max-w-xs text-xs wrap-anywhere whitespace-normal text-destructive">
      {t('channelsPage.table.lastFailure', {
        when: formatDateTime(new Date(failed.created_at)),
        message: failed.error,
      })}
    </p>
  )
}

export function NotificationChannelTable({
  channels,
  action,
}: {
  channels: NotificationChannel[]
  action?: ReactNode
}) {
  const { t } = useTranslation('settings')
  const [testingAll, setTestingAll] = useState(false)
  const canRoute = useAbilities().can('write')
  const filter = useListFilter(
    channels,
    (channel) => `${channel.name} ${channelKindLabel(channel.kind)}`,
  )
  // Outside the table branches, so an emptied list cannot unmount a run.
  const testAllDialog = testingAll ? (
    <Suspense fallback={null}>
      <TestChannelsDialog
        channels={channels}
        onClose={() => {
          setTestingAll(false)
        }}
      />
    </Suspense>
  ) : null
  if (channels.length === 0 && !testingAll) {
    return (
      <EmptyState
        className="gap-2 border-0 bg-transparent py-4"
        icon={<WebhookGlassIcon className="size-6" />}
        title={t('channelsPage.empty.title')}
        description={t('channelsPage.empty.body')}
        action={action}
      />
    )
  }

  const columns: ResponsiveColumn<NotificationChannel>[] = [
    {
      id: 'name',
      primary: true,
      header: t('channelsPage.table.name'),
      cell: (channel) => (
        <span className="font-medium text-foreground">{channel.name}</span>
      ),
    },
    {
      id: 'type',
      header: t('channelsPage.table.type'),
      priority: 2,
      cell: (channel) => {
        return (
          <Badge variant="outline" className="gap-1.5">
            <BrandTile
              name={channelKindBrand(channel.kind)}
              label={channelKindLabel(channel.kind)}
              size="xs"
            />
            {channelKindLabel(channel.kind)}
          </Badge>
        )
      },
    },
    {
      id: 'destination',
      header: t('channelsPage.table.destination'),
      priority: 3,
      cell: (channel) => (
        <span className="block truncate font-mono text-xs text-muted-foreground">
          <ClipReveal text={channel.notify_url} />
          {maskNotifyUrl(channel.notify_url)}
        </span>
      ),
    },
    {
      id: 'status',
      header: t('channelsPage.table.status'),
      cell: (channel) => {
        if (channel.enabled && (channel.failing_streak ?? 0) > 0) {
          return (
            <div className="space-y-1">
              <Badge variant="destructive">
                {t('channelsPage.table.failing', {
                  streak: channel.failing_streak,
                })}
              </Badge>
              <LastFailure channelId={channel.id} />
            </div>
          )
        }
        return channel.enabled ? (
          <Badge variant="success">{t('channelsPage.table.enabled')}</Badge>
        ) : (
          <Badge variant="muted">{t('channelsPage.table.disabled')}</Badge>
        )
      },
    },
    {
      id: 'connected',
      header: t('channelsPage.table.connected'),
      priority: 3,
      cell: (channel) => (
        <span className="text-muted-foreground">
          {formatDate(channel.created_at)}
        </span>
      ),
    },
  ]

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-start justify-end gap-2">
        {filter.filterable ? (
          <div className="mr-auto">
            <ListFilterInput
              value={filter.query}
              onChange={filter.setQuery}
              matched={filter.shown.length}
            />
          </div>
        ) : null}
        <Button
          type="button"
          variant="outline"
          size="sm"
          writeAction
          onClick={() => {
            setTestingAll(true)
          }}
        >
          <SendGlassIcon className="size-5" aria-hidden="true" />
          {t('channelsPage.testAll.open')}
        </Button>
      </div>
      {testAllDialog}
      <ResponsiveTable
        rows={filter.shown}
        columns={columns}
        getRowId={(channel) => channel.id}
        ariaLabel={t('channelsPage.table.label')}
        renderActions={(channel) => (
          <div className="flex flex-wrap items-center justify-end gap-2">
            {canRoute ? <SendAlertsHere channel={channel} /> : null}
            <TestButton channel={channel} />
            <PauseButton channel={channel} />
            <NotificationDeliveryHistoryDialog channel={channel} />
            <EditNotificationChannelDialog channel={channel} />
            <DeleteNotificationChannelDialog channel={channel} />
          </div>
        )}
      />
    </div>
  )
}
