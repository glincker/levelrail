import { LoadError } from '@/components/LoadError'
import { lazy, Suspense, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import {
  BellRingGlassIcon,
  CircleCheckGlassIcon,
  CirclePlusGlassIcon,
  MailGlassIcon,
  SendGlassIcon,
  SmartphoneGlassIcon,
  TriangleAlertGlassIcon,
  WebhookGlassIcon,
} from '@thesvg/ui-react'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { ModalHeader, ModalShell } from '@/components/ui/modal-shell'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import {
  attentionDeliveryKeys,
  attentionDeliveryQueryOptions,
  useSendWarningsToChannel,
} from '../queries/attentionDelivery'
import { toast } from '@/components/ui/toast'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { PresetCards, type PresetCard } from './schedule/PresetCards'
import { RecommendFirstShell } from './schedule/RecommendFirstShell'
import { BrandTile } from './BrandLogoBadge'
import { BrowserPushField } from './BrowserPushField'
import { DescriptorFields } from './DescriptorFields'
import {
  FIELD_RESOURCES,
  fieldDescriptorsQueryOptions,
} from '../queries/fieldDescriptors'
import {
  CHANNEL_KIND_BRAND_ICON,
  CHANNEL_KIND_LABEL,
  channelKindLabel,
  isPluginKind,
} from './notificationChannelKind'
import type {
  BuiltinNotificationChannelKind,
  NotificationChannelKind,
} from '../types/notificationChannel'
import {
  useCreateNotificationChannel,
  useTestNotificationChannel,
} from '../queries/notificationChannels'
import {
  CHANNEL_DEFAULT_VALUES,
  camelToSnake,
  snakeToCamel,
  NOTIFICATION_CHANNEL_KIND_ORDER,
  createChannelSchema,
  resolveNotifyUrl,
  type CreateChannelForm,
} from '../lib/notificationChannelForm'
import { parseWebhook, type PastedWebhook } from '../lib/webhookKind'
import { PasteToFill, type PasteFilled } from './forms/PasteToFill'
import { usePasteT } from './forms/usePasteT'
import { WebhookAuthField } from './WebhookAuthField'
import { withAuthToken } from './webhookAuthUrl'

const PluginChannelCards = lazy(() =>
  import('./PluginChannelCards').then((m) => ({
    default: m.PluginChannelCards,
  })),
)
const PluginCredentialField = lazy(() =>
  import('./PluginChannelCards').then((m) => ({
    default: m.PluginCredentialField,
  })),
)

// The simplest kind (any URL) leads, then the common chat and paging targets.
const DEFAULT_KIND: BuiltinNotificationChannelKind = 'generic'
const PRIMARY_KINDS: BuiltinNotificationChannelKind[] = [
  'generic',
  'email',
  'slack',
  'discord',
  'telegram',
  'ntfy',
  'pagerduty',
]
const MORE_KINDS = NOTIFICATION_CHANNEL_KIND_ORDER.filter(
  (k) => !PRIMARY_KINDS.includes(k),
)
const DIALOG_DEFAULTS: CreateChannelForm = {
  ...CHANNEL_DEFAULT_VALUES,
  kind: DEFAULT_KIND,
  get name() {
    return CHANNEL_KIND_LABEL[DEFAULT_KIND]
  },
}

function ChannelKindIcon({ kind }: { kind: BuiltinNotificationChannelKind }) {
  const brandIcon = CHANNEL_KIND_BRAND_ICON[kind]
  if (brandIcon) {
    return (
      <BrandTile name={brandIcon} label={CHANNEL_KIND_LABEL[kind]} size="xs" />
    )
  }
  if (kind === 'email')
    return <MailGlassIcon className="size-5" aria-hidden="true" />
  if (kind === 'pushover')
    return <BellRingGlassIcon className="size-5" aria-hidden="true" />
  if (kind === 'webpush')
    return <SmartphoneGlassIcon className="size-5" aria-hidden="true" />
  return <WebhookGlassIcon className="size-5" aria-hidden="true" />
}

// Kinds whose destination is a plain URL field, so an unknown address can land there.
const URL_KINDS: ReadonlySet<string> = new Set([
  'slack',
  'discord',
  'telegram',
  'teams',
  'mattermost',
  'lark',
  'rocketchat',
  'webex',
  'googlechat',
  'generic',
  'ntfy',
  'gotify',
  'matrix',
  'zulip',
])

// The global "connect once" flow: picker with real brand marks, inline
// setup guidance, and a "Send test message" action before save.
export function CreateNotificationChannelDialog({
  triggerVariant,
}: Readonly<{ triggerVariant?: 'default' | 'outline' }> = {}) {
  const [open, setOpen] = useState(false)
  const [verified, setVerified] = useState(false)
  const [authToken, setAuthToken] = useState('')
  const [webpushReady, setWebpushReady] = useState(false)
  const [moreOpen, setMoreOpen] = useState(false)
  const tx = useUntypedNamespaceT('connectSetup')
  const tUi = useUntypedNamespaceT('alertUi')
  const tp = usePasteT()
  const createChannel = useCreateNotificationChannel()
  const testChannel = useTestNotificationChannel()
  const { t: tAttention } = useTranslation('attention')
  const queryClient = useQueryClient()
  const sendWarnings = useSendWarningsToChannel()
  const [serverWarnings, setServerWarnings] = useState(false)
  // Only root can read the delivery settings, so others are not offered the switch.
  const { data: delivery } = useQuery({
    ...attentionDeliveryQueryOptions(),
    enabled: open,
  })
  const offerWarnings = Array.isArray(delivery?.channel_ids)
  const { handleSubmit, formState, reset, watch, setValue, getValues } =
    useForm<CreateChannelForm>({
      resolver: zodResolver(createChannelSchema),
      defaultValues: DIALOG_DEFAULTS,
    })
  const kind = watch('kind')
  const fieldSet = useQuery({
    ...fieldDescriptorsQueryOptions(FIELD_RESOURCES.notificationChannel),
    retry: false,
  })
  const descriptorSet = fieldSet.data
  const descriptors = descriptorSet?.fields ?? []
  const descriptorValues = Object.fromEntries(
    Object.entries(watch()).map(([k, v]) => [camelToSnake(k), v]),
  )
  const descriptorErrors = Object.fromEntries(
    Object.entries(formState.errors).map(([k, e]) => [
      camelToSnake(k),
      e.message,
    ]),
  )
  const notifyUrl = watch('notifyUrl')
  const pushoverUserKey = watch('pushoverUserKey')
  const pushoverApiToken = watch('pushoverApiToken')
  const pagerdutyRoutingKey = watch('pagerdutyRoutingKey')
  const resendApiKey = watch('resendApiKey')
  const resendTo = watch('resendTo')
  const opsgenieApiKey = watch('opsgenieApiKey')
  const hasDestination =
    kind === 'pushover'
      ? Boolean(pushoverUserKey.trim() && pushoverApiToken.trim())
      : kind === 'pagerduty'
        ? Boolean(pagerdutyRoutingKey.trim())
        : kind === 'resend'
          ? Boolean(resendApiKey.trim() && resendTo.trim())
          : kind === 'opsgenie'
            ? Boolean(opsgenieApiKey.trim())
            : kind === 'webpush'
              ? webpushReady
              : Boolean(notifyUrl.trim())

  const dirty = Object.entries(watch()).some(
    ([k, v]) => v !== DIALOG_DEFAULTS[k as keyof CreateChannelForm],
  )

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      reset(DIALOG_DEFAULTS)
      setMoreOpen(false)
      setVerified(false)
      setAuthToken('')
      setWebpushReady(false)
      setServerWarnings(false)
      createChannel.reset()
      testChannel.reset()
    }
  }

  function handleKindChange(next: NotificationChannelKind) {
    const prev = getValues('kind')
    const currentName = getValues('name')
    setValue('kind', next, { shouldValidate: formState.isSubmitted })
    // Only replace the suggested name while the operator has not typed their own.
    if (currentName === '' || currentName === channelKindLabel(prev)) {
      setValue('name', channelKindLabel(next))
    }
    // A credential typed for one plugin must not travel to another kind.
    if (next !== prev && (isPluginKind(next) || isPluginKind(prev))) {
      setValue('notifyUrl', '')
    }
    setAuthToken('')
    setVerified(false)
  }

  const parsePaste = (text: string) => {
    const hook = parseWebhook(text)
    return hook && (hook.kind !== null || URL_KINDS.has(kind)) ? hook : null
  }

  function fillFromPaste(hook: PastedWebhook): PasteFilled {
    const before = getValues()
    const beforeToken = authToken
    const switched = hook.kind !== null && hook.kind !== before.kind
    if (switched && hook.kind) handleKindChange(hook.kind)
    setValue('notifyUrl', hook.url, { shouldValidate: formState.isSubmitted })
    setVerified(false)
    const renamed = getValues('name') !== before.name
    const filled = [
      switched && 'kind',
      'destination',
      renamed && 'name',
    ].filter((f): f is string => Boolean(f))
    return {
      what: hook.kind
        ? tp('channel.what', { kind: CHANNEL_KIND_LABEL[hook.kind] })
        : tp('channel.whatUrl'),
      fields: filled.map((f) => tp(`field.${f}`)),
      undo: () => {
        setValue('kind', before.kind)
        setValue('name', before.name)
        setValue('notifyUrl', before.notifyUrl)
        setAuthToken(beforeToken)
        setVerified(false)
      },
    }
  }

  const kindCards = (
    ids: readonly BuiltinNotificationChannelKind[],
  ): PresetCard[] =>
    ids.map((id) => ({
      id,
      label: CHANNEL_KIND_LABEL[id],
      caption: tx(`channels.caption.${id}`, { defaultValue: '' }),
      icon: <ChannelKindIcon kind={id} />,
    }))

  function handleTest() {
    setVerified(false)
    testChannel.mutate(
      {
        kind,
        notify_url: withAuthToken(resolveNotifyUrl(watch()), authToken),
      },
      {
        onSuccess: () => {
          setVerified(true)
          toast.add({ title: tUi('channelForm.testSent'), type: 'success' })
        },
        onError: (error) => {
          toast.add({
            title: tUi('channelForm.testFailed'),
            description: error.message,
            type: 'error',
          })
        },
      },
    )
  }

  const onSubmit = handleSubmit((values) => {
    createChannel.mutate(
      {
        name: values.name.trim(),
        kind: values.kind,
        notify_url: withAuthToken(resolveNotifyUrl(values), authToken),
      },
      {
        onSuccess: (created) => {
          if (offerWarnings && serverWarnings) {
            sendWarnings.mutateAsync(created.id).catch((error: Error) => {
              toast.add({
                title: tAttention('delivery.connectFailed'),
                description: error.message,
                type: 'error',
              })
            })
          } else {
            void queryClient.invalidateQueries({
              queryKey: attentionDeliveryKeys.delivery,
            })
          }
          handleOpenChange(false)
          toast.add({
            title: tUi('channelForm.connected', { name: created.name }),
            type: 'success',
          })
        },
      },
    )
  })

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="md"
      keepOpenOnOutsidePress={dirty}
      trigger={
        <DialogTrigger render={<Button variant={triggerVariant} />}>
          {tUi('channelForm.connect')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle className="flex items-center gap-2">
            <WebhookGlassIcon className="size-5 text-muted-foreground" />
            {tUi('channelForm.connectTitle')}
          </DialogTitle>
          <DialogDescription>
            {tUi('channelForm.connectDescription')}
          </DialogDescription>
        </ModalHeader>
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
        >
          <div className="mb-3">
            <PasteToFill
              secret
              label={tp('channel.label')}
              accepts={tp('channel.accepts')}
              placeholder="https://hooks.slack.com/services/..."
              parse={parsePaste}
              fill={fillFromPaste}
            />
          </div>
          <RecommendFirstShell
            bare
            label={tx('channels.label')}
            advancedOpen={moreOpen}
            onAdvancedChange={setMoreOpen}
            advancedLabel={tx('channels.more')}
            onSubmit={() => undefined}
            recommended={
              <>
                {fieldSet.isError && !descriptorSet ? (
                  <LoadError
                    error={fieldSet.error}
                    onRetry={() => void fieldSet.refetch()}
                  />
                ) : descriptors.length === 0 ? (
                  <Alert variant="destructive">
                    <AlertDescription>
                      {tUi('channelForm.fieldsFailed')}
                    </AlertDescription>
                  </Alert>
                ) : (
                  <DescriptorFields
                    fields={descriptors}
                    values={descriptorValues}
                    idPrefix="channel"
                    errors={descriptorErrors}
                    onChange={(key, value) => {
                      setValue(
                        snakeToCamel(key) as keyof CreateChannelForm,
                        value,
                        { shouldValidate: formState.isSubmitted },
                      )
                      setVerified(false)
                    }}
                    renderField={(f) =>
                      f.id === 'kind' ? (
                        <PresetCards
                          key={f.id}
                          ariaLabel={tx('channels.label')}
                          className="grid-cols-2 sm:grid-cols-4 lg:grid-cols-4"
                          value={kind}
                          onChange={(id) => {
                            handleKindChange(id as NotificationChannelKind)
                          }}
                          cards={kindCards(PRIMARY_KINDS)}
                        />
                      ) : undefined
                    }
                  />
                )}
                {kind === 'generic' ? (
                  <WebhookAuthField
                    id="channel-auth-token"
                    value={authToken}
                    onChange={(value) => {
                      setAuthToken(value)
                      setVerified(false)
                    }}
                  />
                ) : null}
                <Suspense fallback={null}>
                  <PluginChannelCards
                    value={kind}
                    onChange={handleKindChange}
                  />
                  {isPluginKind(kind) ? (
                    <PluginCredentialField
                      id="channel-plugin-credential"
                      kind={kind}
                      value={notifyUrl}
                      error={formState.errors.notifyUrl?.message}
                      onChange={(value) => {
                        setValue('notifyUrl', value, {
                          shouldValidate: formState.isSubmitted,
                        })
                        setVerified(false)
                      }}
                    />
                  ) : null}
                </Suspense>
                {kind === 'webpush' ? (
                  <BrowserPushField onReadyChange={setWebpushReady} />
                ) : null}
                {offerWarnings ? (
                  <label className="flex items-center gap-2 text-sm">
                    <Switch
                      checked={serverWarnings}
                      onCheckedChange={setServerWarnings}
                    />
                    {tAttention('delivery.connectSwitch')}
                  </label>
                ) : null}
                {createChannel.isError ? (
                  <Alert variant="destructive">
                    <TriangleAlertGlassIcon
                      className="text-tone-warning"
                      size="1.7em"
                    />
                    <AlertDescription>
                      {createChannel.error.message}
                    </AlertDescription>
                  </Alert>
                ) : null}
              </>
            }
            advanced={
              <PresetCards
                ariaLabel={tx('channels.more')}
                className="grid-cols-2 sm:grid-cols-4 lg:grid-cols-4"
                value={kind}
                onChange={(id) => {
                  handleKindChange(id as NotificationChannelKind)
                }}
                cards={kindCards(MORE_KINDS)}
              />
            }
            footer={
              <>
                <Button type="submit" disabled={createChannel.isPending}>
                  <CirclePlusGlassIcon className="size-5" aria-hidden="true" />
                  {createChannel.isPending
                    ? tUi('channelForm.connecting')
                    : tUi('channelForm.connect')}
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  disabled={testChannel.isPending || !hasDestination}
                  onClick={handleTest}
                >
                  <SendGlassIcon className="size-5" aria-hidden="true" />
                  {testChannel.isPending
                    ? tUi('channelForm.sending')
                    : tUi('channelForm.sendTest')}
                </Button>
                {verified ? (
                  <span className="flex items-center gap-1 text-xs font-medium text-emerald-600 dark:text-emerald-400">
                    <CircleCheckGlassIcon
                      className="size-5 text-tone-success"
                      aria-hidden="true"
                    />
                    {tUi('channelForm.verified')}
                  </span>
                ) : null}
              </>
            }
          />
        </form>
      </div>
    </ModalShell>
  )
}
