import { lazy, Suspense, useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  RefreshCwGlassIcon,
  SearchGlassIcon,
  SendGlassIcon,
  TrashGlassIcon,
  WrenchGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { formatDateTime } from '@/lib/formatDate'
import { useCanWriteSensitive } from '../../hooks/useCanWriteSensitive'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  checkMailDelivery,
  retryMailCause,
  useMailDelivery,
  type MailCauseGroup,
} from '../../queries/mailDelivery'
import type { MailDnsSpec } from '../../queries/mailDns'
import {
  isHiddenQueueError,
  useInvalidateMail,
} from '../../queries/mailMailboxes'
import { MailDeliveryChecks } from './MailDeliveryChecks'
import { PanelCard, Reason } from './mailPanelUi'

const MailGiveUpDialog = lazy(() => import('./MailGiveUpDialog'))
const MailDnsFixDialog = lazy(() => import('./MailDnsFixDialog'))

const messageOf = (e: unknown) => (e instanceof Error ? e.message : String(e))

/** Why queued mail does not leave: causes first, the raw answer one click away. */
export default function MailDeliveryPanel() {
  const { t } = useTranslation('mailDelivery')
  const [followed, setFollowed] = useState<number[]>([])
  const q = useMailDelivery(followed)
  const canWrite = useCanWriteSensitive()
  const isRoot = useIsRoot()
  const invalidate = useInvalidateMail()
  const [busy, setBusy] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [dropping, setDropping] = useState<number[] | null>(null)
  const [fixing, setFixing] = useState<MailDnsSpec | null>(null)

  const run = useCallback(
    async (name: string, action: () => Promise<void>) => {
      setBusy(name)
      setError(null)
      try {
        await action()
      } catch (e) {
        setError(messageOf(e))
      }
      setBusy('')
      void invalidate()
    },
    [invalidate],
  )

  if (q.isError && isHiddenQueueError(q.error)) return null
  if (q.isError) {
    return (
      <PanelCard label={t('title')} title={t('title')}>
        <p role="alert" className="text-xs text-tone-danger">
          {t('unreadable')} {messageOf(q.error)}
        </p>
        <Button size="sm" variant="outline" onClick={() => void q.refetch()}>
          {t('readAgain')}
        </Button>
      </PanelCard>
    )
  }
  if (!q.data) {
    return (
      <PanelCard label={t('title')} title={t('title')}>
        <p role="status" className="text-xs text-muted-foreground">
          {t('reading')}
        </p>
      </PanelCard>
    )
  }
  const { app, queue, check, broken, can_act: canAct, follow } = q.data
  const why = canWrite ? undefined : t('needsWrite')

  const retry = (
    group: MailCauseGroup,
    includeLastTry: boolean,
    senderDomain?: string,
  ) =>
    run(group.cause, async () => {
      const result = await retryMailCause(
        app,
        group.cause,
        group.messages.map((m) => m.id),
        includeLastTry,
        senderDomain,
      )
      setFollowed(result.ids)
    })
  const runCheck = () =>
    run('check', async () => {
      await checkMailDelivery(app)
    })

  return (
    <PanelCard label={t('title')} title={t('title')}>
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
        <p className="text-muted-foreground">
          {queue.stuck === 0
            ? t('nothingStuck')
            : t('stuck', { total: queue.stuck })}
          {queue.truncated && ` ${t('truncated', { total: queue.total })}`}
        </p>
        <Reason why={why}>
          <Button
            size="sm"
            variant="outline"
            className="gap-1"
            disabled={!canWrite || busy !== ''}
            onClick={() => void runCheck()}
          >
            <SearchGlassIcon size="1.1em" />
            {busy === 'check' ? t('checking') : t('checkNow')}
          </Button>
        </Reason>
      </div>
      {error && (
        <p role="alert" className="text-xs text-tone-danger">
          {error}
        </p>
      )}
      {follow && (
        <p role="status" className="text-xs">
          {t('follow', {
            left: follow.left,
            failed: follow.failed,
            open: follow.sending + follow.waiting,
          })}
        </p>
      )}
      {broken.map((b) => (
        <p
          key={`${b.id}${b.target}`}
          className="text-xs break-words text-tone-danger"
        >
          {t('wentWrong', { target: b.target })} {b.message}
        </p>
      ))}
      <ul className="space-y-2">
        {queue.groups.map((group) => (
          <CauseRow
            key={group.cause}
            group={group}
            why={why}
            canAct={canAct}
            busy={busy}
            onRetry={retry}
            onGiveUp={() => setDropping(group.messages.map((m) => m.id))}
            onCheck={() => void runCheck()}
          />
        ))}
      </ul>
      <MailDeliveryChecks
        check={check}
        canFix={isRoot}
        onFix={(spec) => setFixing(spec)}
      />
      <Suspense fallback={null}>
        {dropping && (
          <MailGiveUpDialog
            app={app}
            ids={dropping}
            onClose={() => {
              setDropping(null)
              void invalidate()
            }}
          />
        )}
        {fixing && (
          <MailDnsFixDialog
            spec={fixing}
            onClose={() => {
              setFixing(null)
              void invalidate()
            }}
            groups={queue.groups.filter((g) => g.action === 'fix_dns')}
            canRetry={canAct && canWrite}
            onRetry={(group) => {
              setFixing(null)
              void retry(group, false, fixing.domain)
            }}
          />
        )}
      </Suspense>
    </PanelCard>
  )
}

interface CauseRowProps {
  group: MailCauseGroup
  why: string | undefined
  canAct: boolean
  busy: string
  onRetry: (group: MailCauseGroup, includeLastTry: boolean) => Promise<void>
  onGiveUp: () => void
  onCheck: () => void
}

function CauseRow({
  group,
  why,
  canAct,
  busy,
  onRetry,
  onGiveUp,
  onCheck,
}: CauseRowProps) {
  const { t } = useTranslation('mailDelivery')
  const [openedAt] = useState(() => Date.now())
  const name = t(`cause.${group.cause}.title`)
  // Trying a receiver that asked to wait again only makes it wait longer.
  const sendable = group.messages.filter(
    (m) =>
      !m.hold &&
      (group.action !== 'wait' || Date.parse(m.next_attempt) <= openedAt),
  )
  const onlyLastTries = sendable.length > 0 && sendable.every((m) => m.last_try)
  const count = onlyLastTries
    ? sendable.length
    : sendable.filter((m) => !m.last_try).length
  const blocked = why !== undefined || busy !== ''
  const giveUpFirst = group.action === 'give_up'
  return (
    <li className="space-y-1.5 rounded-md border border-border p-2.5 text-xs">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="text-sm font-medium">{name}</h3>
        <Badge variant="warning">{t('messages', { total: group.count })}</Badge>
        {group.held > 0 && (
          <Badge variant="muted">{t('held', { total: group.held })}</Badge>
        )}
      </div>
      <p>{t(`cause.${group.cause}.next`)}</p>
      <p className="break-words text-muted-foreground">
        {t('to', {
          domains: group.domains
            .map((d) => `${d.domain} (${d.count})`)
            .join(', '),
        })}{' '}
        {t('since', { time: formatDateTime(new Date(group.oldest)) })}
      </p>
      {group.last_try > 0 && (
        <p className="text-tone-warning">
          {t('lastTry', { total: group.last_try })}
        </p>
      )}
      {group.retry_at && (
        <p className="text-muted-foreground">
          {t('retryFrom', { time: formatDateTime(new Date(group.retry_at)) })}
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        {(group.action === 'fix_dns' ||
          group.action === 'set_reverse_name' ||
          group.action === 'open_port25') && (
          <Reason why={why}>
            <Button
              size="sm"
              className="gap-1"
              disabled={blocked}
              onClick={onCheck}
            >
              <WrenchGlassIcon size="1.1em" />
              {t('findFix')}
            </Button>
          </Reason>
        )}
        {canAct && count > 0 && (
          <Reason why={why}>
            <Button
              size="sm"
              variant="outline"
              className="gap-1"
              aria-label={t('sendAgainFor', { cause: name, total: count })}
              disabled={blocked || group.retry_at !== undefined}
              onClick={() => void onRetry(group, onlyLastTries)}
            >
              {busy === group.cause ? (
                <RefreshCwGlassIcon size="1.1em" />
              ) : (
                <SendGlassIcon size="1.1em" />
              )}
              {t(onlyLastTries ? 'sendLastTry' : 'sendAgain', { total: count })}
            </Button>
          </Reason>
        )}
        {canAct && (
          <Reason why={why}>
            <Button
              size="sm"
              variant={giveUpFirst ? 'default' : 'ghost'}
              className="gap-1"
              aria-label={t('giveUpFor', { cause: name, total: group.count })}
              disabled={blocked}
              onClick={onGiveUp}
            >
              <TrashGlassIcon size="1.1em" />
              {t('giveUp', { total: group.count })}
            </Button>
          </Reason>
        )}
      </div>
      <details>
        <summary className="cursor-pointer text-muted-foreground">
          {t('answers')}
        </summary>
        <ul className="mt-1 space-y-1">
          {group.messages.map((m) => (
            <li key={m.id} className="font-mono break-all">
              {m.id} {m.domain}: {m.answer}
            </li>
          ))}
        </ul>
      </details>
    </li>
  )
}

// ref: 988b226738be
