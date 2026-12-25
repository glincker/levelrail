import { lazy, Suspense, useRef, useState } from 'react'
import { LiftCheck } from '@/components/ui/lift-check'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { zodResolver } from '@hookform/resolvers/zod'
import { Controller, useForm } from 'react-hook-form'
import { z } from 'zod'
import {
  CircleCheckGlassIcon,
  PencilGlassIcon,
  SendGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from '@/components/ui/sheet'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { Field, FieldError, FieldHint, FieldLabel } from '@/components/ui/field'
import { toast } from '@/components/ui/toast'
import { BrandTile } from './BrandLogoBadge'
import {
  CHANNEL_KIND_BRAND_ICON,
  CHANNEL_KIND_LABEL,
  isPluginKind,
} from './notificationChannelKind'
import {
  useTestExistingNotificationChannel,
  useTestNotificationChannel,
  useUpdateNotificationChannel,
} from '../queries/notificationChannels'
import type {
  NotificationChannel,
  NotificationChannelKind,
} from '../types/notificationChannel'
import {
  channelKindSchema,
  destinationForKind,
  NOTIFICATION_CHANNEL_KIND_ORDER,
} from '../lib/notificationChannelForm'
import { ChannelQuietHours } from './ChannelQuietHours'
import { DescriptorFields } from './DescriptorFields'
import {
  FIELD_RESOURCES,
  fieldDescriptorsQueryOptions,
} from '../queries/fieldDescriptors'
import { isFieldVisible } from '../types/fieldDescriptor'
import { ClipReveal } from '@/components/ui/ClipReveal'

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

const editChannelSchema = z
  .object({
    name: z.string().trim().min(1, 'Name is required'),
    kind: channelKindSchema,
    notifyUrl: z.string().trim(),
    enabled: z.boolean(),
    interactiveApprovals: z.boolean(),
    interactiveSecret: z.string().trim(),
    notifyDeviceLogin: z.boolean(),
    notifyDeviceLoginExpired: z.boolean(),
    messageTemplate: z.string().max(2000),
  })
  .superRefine((data, ctx) => {
    // webpush has no destination to edit: every registered browser
    // subscription is the destination, managed from the Browser push
    // field in the create dialog instead.
    if (data.kind !== 'webpush' && !data.notifyUrl) {
      ctx.addIssue({
        code: 'custom',
        message: 'Destination is required',
        path: ['notifyUrl'],
      })
    }
    if (
      data.interactiveApprovals &&
      data.kind !== 'slack' &&
      data.kind !== 'discord'
    ) {
      ctx.addIssue({
        code: 'custom',
        message: 'Interactive approvals only work for Slack or Discord',
        path: ['interactiveApprovals'],
      })
    }
  })

type EditChannelForm = z.infer<typeof editChannelSchema>

// INTERACTIVE_KINDS mirrors notificationChannelsSupportingInteractiveApprovals
// (internal/api/notification_channels.go): only these two kinds can turn
// on interactive approval buttons.
const INTERACTIVE_KINDS = ['slack', 'discord'] as const

// Deliberately simpler than CreateNotificationChannelDialog: that dialog
// decomposes a pushover/resend/opsgenie destination into separate
// credential fields and repacks them into notify_url
// (buildPushoverNotifyUrl and friends), but there is no inverse of that
// packing here to pre-fill those fields back out of an existing
// notify_url. Editing works directly on the one field the server
// actually stores (notify_url), which is also exactly the field the
// motivating bug report (a typo'd webhook URL) needs fixed.
function defaultsFromChannel(channel: NotificationChannel): EditChannelForm {
  return {
    name: channel.name,
    kind: channel.kind,
    notifyUrl: channel.notify_url,
    enabled: channel.enabled,
    interactiveApprovals: channel.interactive_approvals,
    // Always starts blank: the server never echoes a stored secret
    // back (has_interactive_secret is all GET exposes), and leaving
    // this blank on save keeps whatever secret is already stored
    // rather than clearing it (toChannel's own doc comment,
    // internal/api/notification_channels.go).
    interactiveSecret: '',
    notifyDeviceLogin: channel.notify_device_login,
    notifyDeviceLoginExpired: channel.notify_device_login_expired,
    messageTemplate: channel.message_template ?? '',
  }
}

// Edit-via-dialog flow for an existing notification channel: PUT
// /api/v1/notification-channels/{id} is a full replace
// (handleUpdateNotificationChannel's own doc comment), so this form
// starts pre-filled from channel and every field round-trips through the
// same request shape create already uses.
export function EditNotificationChannelDialog({
  channel,
}: {
  channel: NotificationChannel
}) {
  const { t } = useTranslation('attention')
  const [open, setOpen] = useState(false)
  const [verified, setVerified] = useState(false)
  const kindRefs = useRef<(HTMLButtonElement | null)[]>([])
  const updateChannel = useUpdateNotificationChannel()
  const testChannel = useTestNotificationChannel()
  const testExisting = useTestExistingNotificationChannel()
  const defaultValues = defaultsFromChannel(channel)
  const { control, register, handleSubmit, formState, reset, watch, setValue } =
    useForm<EditChannelForm>({
      resolver: zodResolver(editChannelSchema),
      defaultValues,
    })
  const kind = watch('kind')
  const notifyUrl = watch('notifyUrl')
  const interactiveApprovals = watch('interactiveApprovals')
  const { data: descriptorSet } = useQuery({
    ...fieldDescriptorsQueryOptions(FIELD_RESOURCES.notificationChannel),
    retry: false,
  })
  const allFields = descriptorSet?.fields ?? []
  const nameFields = allFields.filter((f) => f.key === 'name')
  const urlFields = allFields.filter((f) => f.key === 'notify_url')
  const hasUrlDescriptor = urlFields.some((f) => isFieldVisible(f, { kind }))
  const descriptorValues = { kind, name: watch('name'), notify_url: notifyUrl }
  const descriptorErrors = {
    name: formState.errors.name?.message,
    notify_url: formState.errors.notifyUrl?.message,
  }
  function handleDescriptorChange(key: string, value: string) {
    if (key === 'name') {
      setValue('name', value, { shouldValidate: formState.isSubmitted })
      return
    }
    setValue('notifyUrl', value, { shouldValidate: formState.isSubmitted })
    setVerified(false)
  }
  function handleKindChange(next: NotificationChannelKind) {
    setValue('notifyUrl', destinationForKind(next, kind, notifyUrl, channel))
    setValue('kind', next, { shouldValidate: formState.isSubmitted })
    setVerified(false)
  }
  const isInteractiveKind = (INTERACTIVE_KINDS as readonly string[]).includes(
    kind,
  )

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      reset(defaultValues)
      setVerified(false)
      updateChannel.reset()
      testChannel.reset()
      testExisting.reset()
    }
  }

  function handleTest() {
    setVerified(false)
    const callbacks = {
      onSuccess: () => {
        setVerified(true)
        toast.add({ title: 'Test notification sent.', type: 'success' })
      },
      onError: (error: Error) => {
        toast.add({
          title: 'Test notification failed.',
          description: error.message,
          type: 'error',
        })
      },
    }
    // An unchanged target is the masked placeholder; only the server holds the real one.
    if (kind === channel.kind && notifyUrl.trim() === channel.notify_url) {
      testExisting.mutate(channel.id, callbacks)
      return
    }
    testChannel.mutate({ kind, notify_url: notifyUrl.trim() }, callbacks)
  }

  const onSubmit = handleSubmit((values) => {
    updateChannel.mutate(
      {
        id: channel.id,
        req: {
          name: values.name.trim(),
          kind: values.kind,
          notify_url: values.notifyUrl.trim(),
          enabled: values.enabled,
          interactive_approvals: values.interactiveApprovals,
          interactive_secret: values.interactiveSecret.trim(),
          notify_device_login: values.notifyDeviceLogin,
          notify_device_login_expired: values.notifyDeviceLoginExpired,
          message_template: values.messageTemplate.trim(),
          project_id: channel.project_id,
        },
      },
      {
        onSuccess: (updated) => {
          handleOpenChange(false)
          toast.add({
            title: `Channel "${updated.name}" updated.`,
            type: 'success',
          })
        },
      },
    )
  })

  return (
    <Sheet open={open} onOpenChange={handleOpenChange}>
      <SheetTrigger render={<Button variant="outline" size="sm" />}>
        <PencilGlassIcon className="size-5" aria-hidden="true" />
        Edit
      </SheetTrigger>
      <SheetContent className="overflow-y-auto sm:max-w-lg">
        <SheetHeader>
          <SheetTitle className="flex items-center gap-2">
            <PencilGlassIcon className="size-5 text-muted-foreground" />
            Edit channel
          </SheetTitle>
          <SheetDescription>
            Fully replaces this channel&apos;s configuration. Its recorded
            delivery history stays attached to the same channel id.
          </SheetDescription>
        </SheetHeader>
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
          className="space-y-4 px-4 pb-4"
        >
          <Field>
            <FieldLabel>Channel type</FieldLabel>
            <Controller
              control={control}
              name="kind"
              render={({ field }) => (
                <div
                  role="radiogroup"
                  aria-label="Channel type"
                  className="grid grid-cols-3 gap-2 sm:grid-cols-6"
                >
                  {NOTIFICATION_CHANNEL_KIND_ORDER.map((option, index) => {
                    const brandIcon = CHANNEL_KIND_BRAND_ICON[option]
                    const selected = field.value === option
                    return (
                      <button
                        key={option}
                        type="button"
                        role="radio"
                        aria-checked={selected}
                        tabIndex={
                          selected || (index === 0 && isPluginKind(field.value))
                            ? 0
                            : -1
                        }
                        ref={(el) => {
                          kindRefs.current[index] = el
                        }}
                        onKeyDown={(e) => {
                          const step =
                            e.key === 'ArrowRight' || e.key === 'ArrowDown'
                              ? 1
                              : e.key === 'ArrowLeft' || e.key === 'ArrowUp'
                                ? -1
                                : 0
                          if (step === 0) return
                          e.preventDefault()
                          const count = NOTIFICATION_CHANNEL_KIND_ORDER.length
                          const next = (index + step + count) % count
                          const target = NOTIFICATION_CHANNEL_KIND_ORDER[next]
                          if (!target) return
                          handleKindChange(target)
                          kindRefs.current[next]?.focus()
                        }}
                        onClick={() => {
                          handleKindChange(option)
                        }}
                        data-selected={selected}
                        className="glinr-lift flex flex-col items-center gap-1.5 p-2.5 text-xs font-medium outline-none"
                      >
                        {selected ? (
                          <LiftCheck className="top-1 right-1 size-4" />
                        ) : null}
                        {brandIcon ? (
                          <BrandTile
                            name={brandIcon}
                            label={CHANNEL_KIND_LABEL[option]}
                            size="sm"
                          />
                        ) : null}
                        <span className="truncate">
                          <ClipReveal text={CHANNEL_KIND_LABEL[option]} />
                          {CHANNEL_KIND_LABEL[option]}
                        </span>
                      </button>
                    )
                  })}
                </div>
              )}
            />
            <Suspense fallback={null}>
              <PluginChannelCards value={kind} onChange={handleKindChange} />
            </Suspense>
          </Field>

          {nameFields.length > 0 ? (
            <DescriptorFields
              fields={nameFields}
              values={descriptorValues}
              idPrefix="edit-channel"
              errors={descriptorErrors}
              onChange={handleDescriptorChange}
            />
          ) : (
            <Field>
              <FieldLabel htmlFor="edit-channel-name">Name</FieldLabel>
              <Input
                id="edit-channel-name"
                placeholder="e.g. Team Slack"
                {...register('name')}
              />
              <FieldError errors={[formState.errors.name]} />
            </Field>
          )}

          {kind === 'webpush' ? (
            <Field>
              <FieldLabel>Destination</FieldLabel>
              <p className="text-xs text-muted-foreground">
                Every browser registered under Settings -&gt; Notification
                channels -&gt; Browser push receives this channel&apos;s
                notifications. There is no per-channel URL to edit.
              </p>
            </Field>
          ) : isPluginKind(kind) ? (
            <Suspense fallback={null}>
              <PluginCredentialField
                id="edit-channel-notify-url"
                kind={kind}
                value={notifyUrl}
                error={formState.errors.notifyUrl?.message}
                onChange={(value) => {
                  handleDescriptorChange('notify_url', value)
                }}
              />
            </Suspense>
          ) : hasUrlDescriptor ? (
            <DescriptorFields
              fields={urlFields}
              values={descriptorValues}
              idPrefix="edit-channel"
              errors={descriptorErrors}
              onChange={handleDescriptorChange}
            />
          ) : (
            <Field>
              <FieldLabel htmlFor="edit-channel-notify-url">
                {kind === 'email'
                  ? 'Notify email address'
                  : kind === 'pagerduty'
                    ? 'Integration/Routing Key'
                    : 'Destination (webhook URL or credential)'}
              </FieldLabel>
              <Input
                id="edit-channel-notify-url"
                {...register('notifyUrl', {
                  onChange: () => {
                    setVerified(false)
                  },
                })}
              />
              <FieldError errors={[formState.errors.notifyUrl]} />
            </Field>
          )}

          <div className="flex items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={
                testChannel.isPending ||
                testExisting.isPending ||
                (kind !== 'webpush' && !notifyUrl.trim())
              }
              onClick={handleTest}
            >
              <SendGlassIcon className="size-5" aria-hidden="true" />
              {testChannel.isPending || testExisting.isPending
                ? 'Sending...'
                : 'Send test message'}
            </Button>
            {verified ? (
              <span className="flex items-center gap-1 text-xs font-medium text-emerald-600 dark:text-emerald-400">
                <CircleCheckGlassIcon
                  className="size-5 text-tone-success"
                  aria-hidden="true"
                />
                Test sent
              </span>
            ) : null}
          </div>

          <Field orientation="horizontal">
            <Controller
              control={control}
              name="enabled"
              render={({ field }) => (
                <Switch
                  id="edit-channel-enabled"
                  checked={field.value}
                  onCheckedChange={field.onChange}
                />
              )}
            />
            <FieldLabel htmlFor="edit-channel-enabled">Enabled</FieldLabel>
          </Field>

          {kind !== 'webpush' ? (
            <Field>
              <FieldLabel htmlFor="edit-channel-message-template">
                {t('channel.messageTemplate')}
              </FieldLabel>
              <Textarea
                id="edit-channel-message-template"
                rows={3}
                {...register('messageTemplate')}
              />
              <FieldHint>{t('channel.messageTemplateHint')}</FieldHint>
            </Field>
          ) : null}

          <Field orientation="horizontal">
            <Controller
              control={control}
              name="notifyDeviceLogin"
              render={({ field }) => (
                <Switch
                  id="edit-channel-notify-device-login"
                  checked={field.value}
                  onCheckedChange={field.onChange}
                />
              )}
            />
            <FieldLabel htmlFor="edit-channel-notify-device-login">
              {t('channel.notifyDeviceLogin')}
            </FieldLabel>
          </Field>
          <FieldHint>{t('channel.notifyDeviceLoginHint')}</FieldHint>

          <Field orientation="horizontal">
            <Controller
              control={control}
              name="notifyDeviceLoginExpired"
              render={({ field }) => (
                <Switch
                  id="edit-channel-notify-device-login-expired"
                  checked={field.value}
                  onCheckedChange={field.onChange}
                />
              )}
            />
            <FieldLabel htmlFor="edit-channel-notify-device-login-expired">
              {t('channel.notifyDeviceLoginExpired')}
            </FieldLabel>
          </Field>
          <FieldHint>{t('channel.notifyDeviceLoginExpiredHint')}</FieldHint>

          {isInteractiveKind ? (
            <>
              <Field orientation="horizontal">
                <Controller
                  control={control}
                  name="interactiveApprovals"
                  render={({ field }) => (
                    <Switch
                      id="edit-channel-interactive-approvals"
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  )}
                />
                <FieldLabel htmlFor="edit-channel-interactive-approvals">
                  Interactive approval buttons
                </FieldLabel>
              </Field>
              <FieldHint>{t('channel.interactiveApprovalsWarning')}</FieldHint>
              {interactiveApprovals ? (
                <Field>
                  <FieldLabel htmlFor="edit-channel-interactive-secret">
                    {kind === 'slack'
                      ? 'Slack signing secret'
                      : 'Discord application public key'}
                  </FieldLabel>
                  <Input
                    id="edit-channel-interactive-secret"
                    type="password"
                    placeholder={
                      channel.has_interactive_secret
                        ? 'Leave blank to keep the current secret'
                        : kind === 'slack'
                          ? 'From Basic Information -> Signing Secret'
                          : 'From General Information -> Public Key'
                    }
                    {...register('interactiveSecret')}
                  />
                  <FieldError errors={[formState.errors.interactiveSecret]} />
                  <FieldHint>
                    Adds real Approve/Deny buttons to the approval message this
                    channel receives. Needs a matching{' '}
                    {kind === 'slack'
                      ? 'Request URL'
                      : 'Interactions Endpoint URL'}{' '}
                    configured on the{' '}
                    {kind === 'slack' ? 'Slack app' : 'Discord application'}{' '}
                    side first; see docs/chat-deploy-approvals.md.
                  </FieldHint>
                </Field>
              ) : null}
            </>
          ) : null}

          {updateChannel.isError ? (
            <Alert variant="destructive">
              <TriangleAlertGlassIcon
                className="text-tone-warning"
                size="1.7em"
              />
              <AlertDescription>{updateChannel.error.message}</AlertDescription>
            </Alert>
          ) : null}

          <SheetFooter>
            <Button type="submit" disabled={updateChannel.isPending}>
              {updateChannel.isPending ? 'Saving...' : 'Save changes'}
            </Button>
          </SheetFooter>
        </form>
        <div className="px-4 pb-4">
          <ChannelQuietHours channelId={channel.id} />
        </div>
      </SheetContent>
    </Sheet>
  )
}
