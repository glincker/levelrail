import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { rememberChoice, useDefaultChoice } from '../hooks/useDefaultChoice'
import { CirclePlusGlassIcon } from '@thesvg/ui-react'
import { DialogTrigger } from '@/components/ui/dialog'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { toast } from '@/components/ui/toast'
import { CreateFlowHeader, CreateFlowShell } from './CreateFlowKit'
import { useCreateDeployNotifyTarget } from '../queries/deployNotify'
import { useNotificationChannelsOptional } from '../queries/notificationChannels'
import { CHANNEL_KIND_LABEL } from './notificationChannelKind'
import { labelOf } from '@/lib/labelOf'
import { NotifyOtherApps } from './deploy/NotifyOtherApps'
import {
  addNotifyTargetToApps,
  type ApplyFailure,
} from '../queries/deployNotify'
import { NoChannelsLink } from './NoChannelsLink'
import { LoadError } from './LoadError'
import { Skeleton } from '@/components/ui/skeleton'

const ChannelTestButton = lazy(() => import('./ChannelTestButton'))

// Attach-an-already-connected-channel flow, replacing the old "type a
// URL, pick a kind" form. Mirrors StorageAttachmentCard's empty state.
export function CreateDeployNotifyTargetDialog({
  appName,
}: {
  appName: string
}) {
  const [open, setOpen] = useState(false)
  const [channelId, setChannelId] = useState('')
  const [enabled, setEnabled] = useState(true)
  const [others, setOthers] = useState<string[]>([])
  const [applying, setApplying] = useState(false)
  const [failed, setFailed] = useState<ApplyFailure[]>([])
  const channelsQuery = useNotificationChannelsOptional()
  const channels = channelsQuery.data ?? []
  const createTarget = useCreateDeployNotifyTarget(appName)
  const { t } = useTranslation('alertUi')

  useDefaultChoice('deployNotify', channels, channelId, setChannelId, open)

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setChannelId('')
      setEnabled(true)
      setOthers([])
      setFailed([])
      createTarget.reset()
    }
  }

  async function finish() {
    setApplying(true)
    const left = await addNotifyTargetToApps(others, {
      channel_id: channelId,
      enabled,
    })
    setApplying(false)
    if (left.length > 0) {
      setFailed(left)
      return
    }
    handleOpenChange(false)
    toast.add({ title: t('deployTarget.added'), type: 'success' })
  }

  function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    if (!channelId) {
      return
    }
    rememberChoice('deployNotify', channelId)
    createTarget.mutate(
      { channel_id: channelId, enabled },
      {
        onSuccess: () => {
          void finish()
        },
      },
    )
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="sm"
      trigger={
        <DialogTrigger render={<Button size="sm" />}>
          {t('deployTarget.add')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        {failed.length > 0 ? (
          <>
            <div role="alert" className="grid gap-2 text-sm">
              <p>{t('deployTarget.partial')}</p>
              <ul className="space-y-1 text-muted-foreground">
                {failed.map((f) => (
                  <li key={f.app} className="break-words">
                    <span className="font-medium">{f.app}</span>: {f.message}
                  </li>
                ))}
              </ul>
            </div>
            <ModalFooter>
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  handleOpenChange(false)
                }}
              >
                {t('deployTarget.close')}
              </Button>
            </ModalFooter>
          </>
        ) : channels.length === 0 ? (
          <>
            <CreateFlowHeader
              icon={
                <CirclePlusGlassIcon
                  className="size-5 text-muted-foreground"
                  aria-hidden="true"
                />
              }
              title={t('deployTarget.addTitle')}
              description={t('deployTarget.addDescription')}
            />
            {channelsQuery.isLoadingError ? (
              <LoadError
                error={channelsQuery.error}
                onRetry={() => void channelsQuery.refetch()}
              />
            ) : channelsQuery.isPending ? (
              <Skeleton className="h-9 w-full" />
            ) : (
              <p className="text-sm text-muted-foreground">
                {t('deployTarget.noChannels')} <NoChannelsLink />
              </p>
            )}
            <ModalFooter>
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  handleOpenChange(false)
                }}
              >
                {t('deployTarget.close')}
              </Button>
            </ModalFooter>
          </>
        ) : (
          <CreateFlowShell
            icon={
              <CirclePlusGlassIcon
                className="size-5 text-muted-foreground"
                aria-hidden="true"
              />
            }
            title={t('deployTarget.addTitle')}
            description={t('deployTarget.addDescription')}
            onSubmit={handleSubmit}
            error={createTarget.isError ? createTarget.error.message : null}
            submitLabel={t('deployTarget.add')}
            submitPendingLabel={t('deployTarget.adding')}
            pending={createTarget.isPending || applying}
            submitDisabled={!channelId}
          >
            <Field>
              <FieldLabel htmlFor="deploy-notify-channel">
                {t('deployTarget.columnChannel')}
              </FieldLabel>
              <Select
                value={channelId}
                onValueChange={(value) => {
                  if (value) {
                    setChannelId(value)
                  }
                }}
              >
                <SelectTrigger id="deploy-notify-channel" className="w-full">
                  <SelectValue placeholder={t('deployTarget.choose')} />
                </SelectTrigger>
                <SelectContent>
                  {channels.map((channel) => (
                    <SelectItem key={channel.id} value={channel.id}>
                      {channel.name} (
                      {labelOf(CHANNEL_KIND_LABEL, channel.kind)})
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <FieldDescription>{t('deployTarget.reuse')}</FieldDescription>
              {channelId ? (
                <Suspense fallback={null}>
                  <ChannelTestButton key={channelId} channelId={channelId} />
                </Suspense>
              ) : null}
            </Field>

            <Field orientation="horizontal">
              <Switch
                id="deploy-notify-enabled"
                checked={enabled}
                onCheckedChange={setEnabled}
              />
              <FieldLabel htmlFor="deploy-notify-enabled">
                {t('deployTarget.enabled')}
              </FieldLabel>
            </Field>

            <NotifyOtherApps
              appName={appName}
              selected={others}
              onChange={setOthers}
            />
          </CreateFlowShell>
        )}
      </div>
    </ModalShell>
  )
}
