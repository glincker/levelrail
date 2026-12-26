import { lazy, Suspense, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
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

// The global "connect once" flow: picker with real brand marks, inline
// setup guidance, and a "Send test message" action before save.
export function CreateNotificationChannelDialog({
  triggerVariant,
}: Readonly<{ triggerVariant?: 'default' | 'outline' }> = {}) {
  const [open, setOpen] = useState(false)
  const [verified, setVerified] = useState(false)
  const [webpushReady, setWebpushReady] = useState(false)
  const [moreOpen, setMoreOpen] = useState(false)
  const tx = useUntypedNamespaceT('connectSetup')
  const tUi = useUntypedNamespaceT('alertUi')
  const createChannel = useCreateNotificationChannel()
  const testChannel = useTestNotificationChannel()
  const { handleSubmit, formState, reset, watch, setValue, getValues } =
    useForm<CreateChannelForm>({
      resolver: zodResolver(createChannelSchema),
      defaultValues: DIALOG_DEFAULTS,
    })
  const kind = watch('kind')
  const { data: descriptorSet } = useQuery({
    ...fieldDescriptorsQueryOptions(FIELD_RESOURCES.notificationChannel),
    retry: false,
  })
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
      setWebpushReady(false)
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
    setVerified(false)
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
      { kind, notify_url: resolveNotifyUrl(watch()) },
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
        notify_url: resolveNotifyUrl(values),
      },
      {
        onSuccess: (created) => {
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
          <RecommendFirstShell
            bare
            label={tx('channels.label')}
            advancedOpen={moreOpen}
            onAdvancedChange={setMoreOpen}
            advancedLabel={tx('channels.more')}
            onSubmit={() => undefined}
            recommended={
              <>
                {descriptors.length === 0 ? (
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
