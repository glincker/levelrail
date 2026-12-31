import { LoadError } from '@/components/LoadError'
import { useId, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useBlocker } from '@tanstack/react-router'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { Progress } from '@/components/ui/progress'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import {
  deleteChannel,
  itemKey,
  replaceChannel,
  scanChannelUses,
  type ChannelUse,
  type MoveProgress,
  type MoveResult,
  type ReplaceOutcome,
  type Unchecked,
} from '../../lib/channelReplace'
import { useRootAnswer } from '../../hooks/useIsRoot'
import { alertRouteKeys } from '../../queries/alertRoutes'
import { appKeys } from '../../queries/apps'
import {
  notificationChannelKeys,
  useNotificationChannelsOptional,
} from '../../queries/notificationChannels'
import type { NotificationChannel } from '../../types/notificationChannel'

const USE_KINDS = ['rule', 'deploy', 'route'] as const

// An ended session must still reach sign in, or a signed out user keeps seeing cached data.
const leavingForAnotherPage = ({ next }: { next: { pathname: string } }) =>
  next.pathname !== '/login'

function UseLine({ use, result }: { use: ChannelUse; result?: MoveResult }) {
  const { t } = useTranslation('alertRouting')
  return (
    <li className="break-all">
      {use.kind === 'deploy'
        ? t('replaceChannel.item.deploy', { app: use.app })
        : use.kind === 'rule'
          ? t('replaceChannel.item.rule', { name: use.name, app: use.app })
          : t('replaceChannel.item.route', { name: use.name })}
      {result ? (
        <span
          className={
            result.state === 'moved' || result.state === 'gone'
              ? 'text-muted-foreground'
              : 'text-destructive'
          }
        >
          {' '}
          {t(`replaceChannel.state.${result.state}`)}
          {result.message ? `: ${result.message}` : null}
        </span>
      ) : null}
    </li>
  )
}

function UncheckedList({ items }: { items: Unchecked[] }) {
  const { t } = useTranslation('alertRouting')
  if (items.length === 0) return null
  return (
    <div role="alert" className="grid gap-1 text-sm text-destructive">
      <p className="font-medium">{t('replaceChannel.unchecked.title')}</p>
      <ul className="grid max-h-32 gap-1 overflow-y-auto">
        {items.map((item) => (
          <li key={`${item.what}:${item.app ?? ''}`} className="break-all">
            {t(`replaceChannel.unchecked.${item.what}`, { app: item.app })}
            {item.message ? `: ${item.message}` : null}
          </li>
        ))}
      </ul>
    </div>
  )
}

export function ChannelReplacePanel({
  channel,
  onClose,
}: {
  channel: NotificationChannel
  onClose: () => void
}) {
  const { t } = useTranslation('alertRouting')
  const id = useId()
  const queryClient = useQueryClient()
  const [to, setTo] = useState('')
  const [busy, setBusy] = useState(false)
  const [progress, setProgress] = useState<MoveProgress | null>(null)
  const [outcome, setOutcome] = useState<ReplaceOutcome | null>(null)
  const [deleteProblem, setDeleteProblem] = useState<string | null>(null)
  const role = useRootAnswer()
  const seesAll = role.root === true
  const scanKey = ['channel-replace', channel.id, seesAll]
  const scan = useQuery({
    queryKey: scanKey,
    queryFn: () => scanChannelUses(channel.id, seesAll),
    enabled: role.root !== undefined || role.failed,
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  })
  const channels = useNotificationChannelsOptional()
  const targets = (channels.data ?? []).filter(
    (c) => c.id !== channel.id && c.enabled,
  )
  const target = targets.find((c) => c.id === to)

  const blocker = useBlocker({
    shouldBlockFn: leavingForAnotherPage,
    disabled: !busy,
    enableBeforeUnload: () => busy,
    withResolver: true,
  })

  const uses = scan.data?.uses ?? []
  const unchecked = scan.data?.unchecked ?? []
  const moves = outcome?.kind === 'moved' ? outcome.moves : []
  const results = new Map(moves.map((m) => [itemKey(m.use), m]))
  const rows = [
    ...moves.map((m) => m.use),
    ...uses.filter((u) => !results.has(itemKey(u))),
  ]
  const unused = scan.data && rows.length === 0 && unchecked.length === 0

  function refresh() {
    void queryClient.invalidateQueries({ queryKey: alertRouteKeys.all })
    void queryClient.invalidateQueries({ queryKey: appKeys.all })
  }

  // Invalidating removes this row, so it is the last thing done.
  function finishDeleted(description?: string) {
    toast.add({
      title: t('replaceChannel.deleted', { name: channel.name }),
      description,
      type: 'success',
    })
    onClose()
    void queryClient.invalidateQueries({
      queryKey: notificationChannelKeys.list(),
    })
  }

  function report(title: string, description: string) {
    setDeleteProblem(description ? `${title} ${description}` : title)
    toast.add({ title, description, type: 'error' })
  }

  async function move() {
    if (!target) return
    setBusy(true)
    setOutcome(null)
    setDeleteProblem(null)
    setProgress(null)
    const result = await replaceChannel(
      channel.id,
      target.id,
      uses,
      setProgress,
      seesAll,
    )
    setBusy(false)
    setOutcome(result)
    if (result.kind === 'test_failed') return
    refresh()
    queryClient.setQueryData(scanKey, result.left)
    const count = result.moves.filter((m) => m.state === 'moved').length
    const summary = t('replaceChannel.movedCount', { count, to: target.name })
    if (result.channel.state === 'deleted') {
      finishDeleted(summary)
      return
    }
    const title =
      result.channel.state === 'unclear'
        ? t('replaceChannel.deleteUnclear', { name: channel.name })
        : t('replaceChannel.kept', { name: channel.name })
    const detail =
      result.channel.state === 'kept' ? '' : ` ${result.channel.message}`
    report(title, `${summary}${detail}`)
  }

  async function removeOnly() {
    setBusy(true)
    setDeleteProblem(null)
    setProgress(null)
    const result = await deleteChannel(channel.id)
    setBusy(false)
    if (result.state === 'deleted') {
      refresh()
      finishDeleted()
      return
    }
    report(
      result.state === 'unclear'
        ? t('replaceChannel.deleteUnclear', { name: channel.name })
        : t('replaceChannel.deleteRefused', { name: channel.name }),
      result.message,
    )
  }

  function close() {
    if (!busy) onClose()
  }

  return (
    <>
      <ModalShell
        open
        onOpenChange={(open) => {
          if (!open) close()
        }}
        keepOpenOnOutsidePress
        size="md"
        title={
          <span className="flex items-center gap-1.5 text-destructive">
            <TriangleAlertGlassIcon
              className="size-6 text-tone-warning"
              aria-hidden="true"
            />
            {t('replaceChannel.title', { name: channel.name })}
          </span>
        }
        subtitle={t('replaceChannel.subtitle')}
        focusBody
      >
        <div className="grid gap-4">
          {scan.isPending ? (
            <p role="status" className="text-sm text-muted-foreground">
              {t('replaceChannel.checking')}
            </p>
          ) : null}
          {scan.isError ? (
            <LoadError error={scan.error} onRetry={() => void scan.refetch()} />
          ) : null}
          {unused ? (
            <p className="text-sm">{t('replaceChannel.unused')}</p>
          ) : null}
          {rows.length > 0 ? (
            <div className="grid gap-2 text-sm">
              <p className="font-medium">
                {USE_KINDS.map((kind) =>
                  t(`replaceChannel.count.${kind}`, {
                    count: uses.filter((u) => u.kind === kind).length,
                  }),
                ).join(', ')}
              </p>
              <ul className="grid max-h-48 gap-1 overflow-y-auto">
                {rows.map((use) => (
                  <UseLine
                    key={itemKey(use)}
                    use={use}
                    result={results.get(itemKey(use))}
                  />
                ))}
              </ul>
            </div>
          ) : null}
          <UncheckedList items={unchecked} />
          {scan.data ? (
            <p className="text-sm text-muted-foreground">
              {t('replaceChannel.checkYourself')} {t('replaceChannel.lost')}
            </p>
          ) : null}
          {channel.interactive_approvals ||
          channel.notify_device_login ||
          channel.notify_device_login_expired ? (
            <p className="text-sm text-destructive">
              {t('replaceChannel.lostNotices')}
            </p>
          ) : null}
          {uses.length > 0 ? (
            <Field>
              <FieldLabel htmlFor={`${id}-to`}>
                {t('replaceChannel.target')}
              </FieldLabel>
              <NativeSelect
                id={`${id}-to`}
                value={to}
                disabled={busy}
                onChange={(event) => {
                  setTo(event.target.value)
                  setOutcome(null)
                }}
              >
                <option value="">{t('replaceChannel.choose')}</option>
                {targets.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </NativeSelect>
              <FieldDescription>
                {channels.isError
                  ? channels.error.message
                  : channels.data && targets.length === 0
                    ? t('replaceChannel.noTarget')
                    : target?.project_id
                      ? t('replaceChannel.projectLimit')
                      : t('replaceChannel.testFirst')}
              </FieldDescription>
            </Field>
          ) : null}
          {outcome?.kind === 'test_failed' ? (
            <p role="alert" className="text-sm break-all text-destructive">
              {outcome.unclear
                ? t('replaceChannel.testUnclear')
                : t('replaceChannel.testFailed', { message: outcome.message })}
            </p>
          ) : null}
          {deleteProblem ? (
            <p role="alert" className="text-sm break-all text-destructive">
              {deleteProblem}
            </p>
          ) : null}
          {busy ? (
            <div className="grid gap-2">
              <Progress
                value={progress?.total ? progress.done : null}
                max={progress?.total || 100}
                aria-label={t('replaceChannel.progress')}
                className={cn(
                  'motion-reduce:[&_[data-slot=progress-indicator]]:animate-none motion-reduce:[&_[data-slot=progress-indicator]]:transition-none',
                  !progress?.total &&
                    '[&_[data-slot=progress-indicator]]:w-1/3 [&_[data-slot=progress-indicator]]:animate-pulse',
                )}
              />
              <p role="status" className="text-sm text-muted-foreground">
                {t('replaceChannel.keepOpen')}
              </p>
            </div>
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              disabled={busy}
              onClick={close}
            >
              {t('replaceChannel.cancel')}
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={busy || scan.isPending}
              onClick={() => {
                void removeOnly()
              }}
            >
              {unused
                ? t('replaceChannel.delete')
                : t('replaceChannel.deleteAnyway')}
            </Button>
            {uses.length > 0 ? (
              <Button
                type="button"
                disabled={busy || !target}
                onClick={() => {
                  void move()
                }}
              >
                {target
                  ? t('replaceChannel.moveTo', { to: target.name })
                  : t('replaceChannel.move')}
              </Button>
            ) : null}
          </ModalFooter>
        </div>
      </ModalShell>
      <ConfirmDialog
        open={blocker.status === 'blocked'}
        onOpenChange={(open) => {
          if (!open && blocker.status === 'blocked') blocker.reset()
        }}
        title={t('replaceChannel.leaveTitle')}
        description={t('replaceChannel.leaveBody')}
        confirmLabel={t('replaceChannel.leave')}
        cancelLabel={t('replaceChannel.stay')}
        onConfirm={() => {
          if (blocker.status === 'blocked') blocker.proceed()
        }}
      />
    </>
  )
}

// ref: be9630b09988
