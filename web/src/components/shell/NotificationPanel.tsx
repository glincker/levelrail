import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  BellOffGlassIcon,
  CircleCheckGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { PopoverHeader, PopoverTitle } from '@/components/ui/popover'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { cn } from '@/lib/utils'
import { RoleGate } from '@/components/ui/RoleGate'
import { useInboxUnreadCount, useMarkInboxRead } from '../../queries/inbox'
import { useDismissAttentionItem } from '../../queries/deviceAuth'
import {
  markAllRead,
  type groupNotifications,
  type ShellNotification,
} from './notifications'
import { setReadIds, type useReadIds } from './readStore'
import { snoozeNow, unsnoozeNow, type useSnoozed } from './snoozeStore'

const SEVERITY_DOT: Record<ShellNotification['severity'], string> = {
  critical: 'bg-destructive',
  warning: 'bg-warning',
  info: 'bg-info',
}

// Popover body only, split out so the shell does not carry it before the bell opens.
export function NotificationPanel({
  list,
  incomplete = false,
  onRetry,
  groups,
  unread,
  readIds: ids,
  readSet: set,
  snoozedCount,
  showSnoozed,
  onToggleSnoozed,
  isSnoozed,
}: {
  list: ShellNotification[]
  incomplete?: boolean
  onRetry?: () => void
  groups: ReturnType<typeof groupNotifications>
  unread: number
  readIds: ReturnType<typeof useReadIds>['ids']
  readSet: ReturnType<typeof useReadIds>['set']
  snoozedCount: number
  showSnoozed: boolean
  onToggleSnoozed: () => void
  isSnoozed: ReturnType<typeof useSnoozed>['isSnoozed']
}) {
  const dismiss = useDismissAttentionItem()
  const inboxUnread = useInboxUnreadCount()
  const markInbox = useMarkInboxRead()
  const { t } = useTranslation('attention', { useSuspense: false })
  const { t: tShell } = useTranslation('common', { useSuspense: false })
  const { t: tInbox } = useTranslation('inbox', { useSuspense: false })
  const { t: tDashboard } = useTranslation('dashboard', { useSuspense: false })
  return (
    <>
      <PopoverHeader className="flex-row items-center justify-between">
        <PopoverTitle>{tShell('shell.notifications.title')}</PopoverTitle>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={unread === 0}
          onClick={() => setReadIds(markAllRead(new Set(ids), list))}
        >
          {tShell('shell.notifications.markAllRead')}
        </Button>
      </PopoverHeader>
      {snoozedCount > 0 ? (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          className="self-start"
          aria-pressed={showSnoozed}
          onClick={onToggleSnoozed}
        >
          {t('setup.snoozedCount', { count: snoozedCount })}
        </Button>
      ) : null}
      {incomplete ? (
        <div className="flex flex-wrap items-center gap-2 px-2">
          <p role="alert" className="text-sm text-tone-warning">
            {tDashboard('strip.unchecked')}
          </p>
          {onRetry ? (
            <Button type="button" size="sm" variant="outline" onClick={onRetry}>
              {tShell('routeError.unreachable.retry')}
            </Button>
          ) : null}
        </div>
      ) : null}
      {groups.length === 0 ? (
        incomplete ? null : (
          <div className="flex flex-col items-center gap-1.5 px-2 py-6 text-center">
            <CircleCheckGlassIcon
              aria-hidden="true"
              className="size-8 text-muted-foreground"
            />
            <p className="text-sm text-muted-foreground">
              {tShell('shell.notifications.caughtUp')}
            </p>
          </div>
        )
      ) : (
        <div className="flex max-h-96 flex-col gap-2 overflow-y-auto">
          {groups.map((g) => (
            <section key={g.group} aria-label={g.label}>
              <h3 className="px-2 py-1 text-xs font-medium text-muted-foreground">
                {g.group === 'setup'
                  ? t('setup.title', { count: g.items.length })
                  : g.label}
              </h3>
              <ul>
                {g.items.map((n) => (
                  <li key={n.id} className="flex items-start">
                    <Link
                      to={n.href}
                      onClick={() => setReadIds(markAllRead(new Set(ids), [n]))}
                      className="flex min-w-0 flex-1 items-start gap-2.5 rounded-lg px-2 py-2 hover:bg-muted"
                    >
                      <span
                        role="img"
                        aria-label={tInbox(`severity.${n.severity}`)}
                        title={tInbox(`severity.${n.severity}`)}
                        className={cn(
                          'mt-1.5 size-2 shrink-0 rounded-full',
                          set.has(n.id)
                            ? 'bg-muted-foreground/30'
                            : SEVERITY_DOT[n.severity],
                        )}
                      />
                      <span className="min-w-0 flex-1">
                        <span
                          className={cn(
                            'line-clamp-2 block text-sm break-words',
                            set.has(n.id)
                              ? 'text-muted-foreground'
                              : 'font-medium',
                          )}
                        >
                          <ClipReveal text={n.title} />
                          {n.title}
                        </span>
                        <span className="line-clamp-2 block text-xs break-words text-muted-foreground">
                          <ClipReveal text={n.detail} />
                          {n.detail}
                        </span>
                      </span>
                    </Link>
                    {n.snoozeId ? (
                      <SetupActions
                        id={n.snoozeId}
                        snoozed={isSnoozed(n.snoozeId)}
                      />
                    ) : null}
                    {n.dismissKey ? (
                      <Button
                        type="button"
                        size="icon-sm"
                        variant="ghost"
                        aria-label={t('deviceLogin.dismiss')}
                        disabled={dismiss.isPending}
                        onClick={() => {
                          if (n.dismissKey) {
                            dismiss.mutate(n.dismissKey)
                          }
                        }}
                      >
                        <XGlassIcon size="1.4em" />
                      </Button>
                    ) : null}
                  </li>
                ))}
              </ul>
            </section>
          ))}
        </div>
      )}
      <Link
        to="/alerts"
        className="mt-1 flex items-center justify-between rounded-lg px-2 py-2 text-sm hover:bg-muted"
      >
        <span>{tInbox('bell.link')}</span>
        {(inboxUnread.data ?? 0) > 0 ? (
          <span className="text-xs text-muted-foreground">
            {tInbox('bell.unread', { count: inboxUnread.data })}
          </span>
        ) : null}
      </Link>
      {(inboxUnread.data ?? 0) > 0 ? (
        <RoleGate ability="write">
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="self-end"
            aria-label={`${tInbox('bell.link')}: ${tInbox('markAllRead')}`}
            disabled={markInbox.isPending}
            onClick={() => {
              markInbox.mutate({ all: true })
            }}
          >
            {tInbox('markAllRead')}
          </Button>
        </RoleGate>
      ) : null}
    </>
  )
}

function SetupActions({ id, snoozed }: { id: string; snoozed: boolean }) {
  const { t } = useTranslation('attention', { useSuspense: false })
  if (snoozed) {
    return (
      <Button
        type="button"
        size="sm"
        variant="ghost"
        onClick={() => {
          unsnoozeNow(id)
        }}
      >
        {t('setup.restore')}
      </Button>
    )
  }
  return (
    <>
      <Button
        type="button"
        size="icon-sm"
        variant="ghost"
        aria-label={t('setup.snooze')}
        title={t('setup.snooze')}
        onClick={() => {
          snoozeNow(id, '1d')
        }}
      >
        <BellOffGlassIcon size="1.4em" />
      </Button>
      <Button
        type="button"
        size="icon-sm"
        variant="ghost"
        aria-label={t('setup.dismiss')}
        title={t('setup.dismiss')}
        onClick={() => {
          snoozeNow(id, 'forever')
        }}
      >
        <XGlassIcon size="1.4em" />
      </Button>
    </>
  )
}

// ref: f2858d718e29
