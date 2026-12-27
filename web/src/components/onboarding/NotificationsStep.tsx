import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ExternalLinkGlassIcon,
  MailGlassIcon,
  PlusGlassIcon,
  SendGlassIcon,
  WebhookGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { useAppForm } from '../../hooks/useAppForm'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import {
  CHANNEL_DEFAULT_VALUES,
  CHANNEL_KIND_META,
  camelToSnake,
  createChannelSchema,
  resolveNotifyUrl,
  snakeToCamel,
  type CreateChannelForm,
} from '../../lib/notificationChannelForm'
import {
  FIELD_RESOURCES,
  fieldDescriptorsQueryOptions,
} from '../../queries/fieldDescriptors'
import {
  useCreateNotificationChannel,
  useNotificationChannelsOptional,
  useTestExistingNotificationChannel,
  useTestNotificationChannel,
} from '../../queries/notificationChannels'
import type {
  BuiltinNotificationChannelKind,
  NotificationChannel,
  NotificationChannelKind,
} from '../../types/notificationChannel'
import { BrandTile } from '../BrandLogoBadge'
import { DescriptorFields } from '../DescriptorFields'
import { useEmailSuggestions } from '../email/useEmailSuggestions'
import {
  CHANNEL_KIND_BRAND_ICON,
  CHANNEL_KIND_LABEL,
  channelKindLabel,
} from '../notificationChannelKind'
import { LogoTiles } from './LogoTiles'
import { ConnectedRow, MiniWizard } from './MiniWizard'
import { SendAlertsHere } from './SendAlertsHere'

const KINDS: readonly BuiltinNotificationChannelKind[] = [
  'slack',
  'discord',
  'telegram',
  'email',
  'ntfy',
  'pagerduty',
  'teams',
  'generic',
]
const STAGES = ['pick', 'destination', 'connected'] as const
const SHOWN = 4

function KindMark({ kind }: { kind: NotificationChannelKind }) {
  // A plugin channel has no brand of its own, so it gets the plain mark.
  const brand =
    kind in CHANNEL_KIND_BRAND_ICON
      ? CHANNEL_KIND_BRAND_ICON[kind as BuiltinNotificationChannelKind]
      : undefined
  if (brand) return <BrandTile name={brand} label={channelKindLabel(kind)} />
  const Icon = kind === 'email' ? MailGlassIcon : WebhookGlassIcon
  return (
    <span className="flex size-(--glinr-tile-size) shrink-0 items-center justify-center rounded-lg bg-foreground/6">
      <Icon aria-hidden="true" className="size-6 text-brand" />
    </span>
  )
}

function ChannelRow({ channel }: { channel: NotificationChannel }) {
  const { t } = useTranslation('onboarding')
  const test = useTestExistingNotificationChannel()
  return (
    <ConnectedRow
      mark={<KindMark kind={channel.kind} />}
      name={channel.name}
      tone={test.isError ? 'danger' : test.isSuccess ? 'success' : 'muted'}
      detail={
        test.isError
          ? test.error.message
          : test.isSuccess
            ? t('notifications.sent')
            : channelKindLabel(channel.kind)
      }
    >
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={test.isPending}
        onClick={() => test.mutate(channel.id)}
      >
        <SendGlassIcon aria-hidden="true" />
        {t('notifications.test')}
      </Button>
    </ConnectedRow>
  )
}

function DestinationForm({
  kind,
  account,
  onSaved,
}: {
  kind: BuiltinNotificationChannelKind
  /** The signed-in address, the likeliest place for an email alert. */
  account: string
  onSaved: () => void
}) {
  // The field labels live in the integrations file, which must be loaded too.
  const { t } = useTranslation(['onboarding', 'integrations'])
  const create = useCreateNotificationChannel()
  const test = useTestNotificationChannel()
  const fields = useQuery({
    ...fieldDescriptorsQueryOptions(FIELD_RESOURCES.notificationChannel),
    retry: false,
  })
  const form = useAppForm<CreateChannelForm>(createChannelSchema, {
    defaultValues: {
      ...CHANNEL_DEFAULT_VALUES,
      kind,
      name: CHANNEL_KIND_LABEL[kind],
      notifyUrl: kind === 'email' ? account : '',
    },
  })
  const { formState, setValue, watch } = form
  const guide = CHANNEL_KIND_META[kind].href
  const byWireKey = <T,>(entries: [string, T][]) =>
    Object.fromEntries(entries.map(([k, v]) => [camelToSnake(k), v]))

  if (fields.isPending)
    return <Skeleton aria-hidden="true" className="h-32 w-full rounded-2xl" />
  if (!fields.data?.fields.length)
    return (
      <div
        role="alert"
        className="flex flex-wrap items-center justify-between gap-3 rounded-2xl bg-tone-warning-soft px-4 py-3"
      >
        <p className="text-base">{t('notifications.fieldsFailed')}</p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => void fields.refetch()}
        >
          {t('errors.retry')}
        </Button>
      </div>
    )

  const submit = form.handleSubmit((values) =>
    create.mutate(
      {
        name: values.name.trim(),
        kind,
        notify_url: resolveNotifyUrl(values),
      },
      { onSuccess: onSaved },
    ),
  )
  const sendTest = form.handleSubmit((values) =>
    test.mutate({ kind, notify_url: resolveNotifyUrl(values) }),
  )
  const failure = create.error ?? test.error
  return (
    <form noValidate className="space-y-4" onSubmit={(e) => void submit(e)}>
      <div className="grid gap-4 sm:grid-cols-2">
        <DescriptorFields
          // The message template and other extras live in Settings.
          fields={fields.data.fields.filter((f) => f.required)}
          values={byWireKey(Object.entries(watch()))}
          errors={byWireKey(
            Object.entries(formState.errors).map(([k, e]) => [k, e.message]),
          )}
          idPrefix="onboarding-channel"
          onChange={(key, value) => {
            setValue(snakeToCamel(key) as keyof CreateChannelForm, value, {
              shouldValidate: formState.isSubmitted,
            })
            test.reset()
          }}
        />
      </div>
      {guide ? (
        <a
          href={guide}
          target="_blank"
          rel="noreferrer"
          className="inline-flex items-center gap-1.5 text-sm underline underline-offset-4"
        >
          {t('notifications.guide', { service: CHANNEL_KIND_LABEL[kind] })}
          <ExternalLinkGlassIcon aria-hidden="true" className="size-4.5" />
        </a>
      ) : null}
      {failure ? (
        <p role="alert" className="text-sm text-destructive wrap-anywhere">
          {failure.message}
        </p>
      ) : null}
      <div className="flex flex-wrap items-center gap-2">
        <Button type="submit" disabled={create.isPending}>
          {t('notifications.connect')}
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={test.isPending}
          onClick={() => void sendTest()}
        >
          <SendGlassIcon aria-hidden="true" />
          {t('notifications.test')}
        </Button>
        {test.isSuccess ? (
          <span role="status" className="text-sm text-tone-success">
            {t('notifications.sent')}
          </span>
        ) : null}
      </div>
    </form>
  )
}

function NotificationsWizard({
  channels,
}: {
  channels: readonly NotificationChannel[]
}) {
  const { t } = useTranslation('onboarding')
  const tx = useUntypedNamespaceT('connectSetup')
  // The account address, or null when it is not one.
  const account = useEmailSuggestions().replyTo ?? ''
  const [stage, setStage] = useState<(typeof STAGES)[number]>(
    channels.length > 0 ? 'connected' : 'pick',
  )
  const [kind, setKind] = useState<BuiltinNotificationChannelKind>('slack')
  return (
    <MiniWizard
      title={t(`notifications.${stage}`, {
        service: CHANNEL_KIND_LABEL[kind],
      })}
      index={STAGES.indexOf(stage)}
      count={STAGES.length}
      onBack={stage === 'destination' ? () => setStage('pick') : undefined}
    >
      {stage === 'pick' ? (
        <LogoTiles
          label={t('notifications.pick')}
          onPick={(id) => {
            const next = KINDS.find((k) => k === id)
            if (!next) return
            setKind(next)
            setStage('destination')
          }}
          tiles={KINDS.map((id) => ({
            id,
            name: CHANNEL_KIND_LABEL[id],
            mark: <KindMark kind={id} />,
            hint: tx(`channels.caption.${id}`, { defaultValue: '' }),
          }))}
        />
      ) : null}
      {stage === 'destination' ? (
        <DestinationForm
          key={kind}
          kind={kind}
          account={account}
          onSaved={() => setStage('connected')}
        />
      ) : null}
      {stage === 'connected' ? (
        <div className="space-y-4">
          <ul className="space-y-2">
            {channels.slice(0, SHOWN).map((channel) => (
              <li key={channel.id} className="space-y-2">
                <ChannelRow channel={channel} />
                <SendAlertsHere channel={channel} />
              </li>
            ))}
          </ul>
          <Button
            type="button"
            variant="outline"
            onClick={() => setStage('pick')}
          >
            <PlusGlassIcon aria-hidden="true" />
            {t('wizard.another')}
          </Button>
        </div>
      ) : null}
    </MiniWizard>
  )
}

/** NotificationsStep connects a place for alerts: service, destination, then a test message. */
export default function NotificationsStep() {
  const channels = useNotificationChannelsOptional()
  if (channels.isPending)
    return <Skeleton aria-hidden="true" className="h-48 w-full rounded-2xl" />
  return <NotificationsWizard channels={channels.data ?? []} />
}

// ref: 4520be9d931d
