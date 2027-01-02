import { lazy, Suspense, useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { BellGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { CountBadge } from './CountBadge'
import { useIdlePreload } from '@/lib/lazyDialog'
import { useReadIds } from './readStore'
import { useSnoozed } from './snoozeStore'
import { pollUnlessMissing } from '../../lib/pollUnlessMissing'
import { useActivityEvents } from '../../queries/activity'
import { useDeployApprovalsOptional } from '../../queries/deployApprovals'
import { failedDeploysQueryOptions } from '../../queries/failedDeploys'
import { previewsOverviewQueryOptions } from '../../queries/previewsOverview'
import { useAttentionItems } from '../../queries/attention'
import { useInboxUnreadCount } from '../../queries/inbox'
import { setAppBadge } from '../../lib/appBadge'
import {
  buildNotifications,
  groupNotifications,
  unreadCount,
} from './notifications'

const loadPanel = () => import('./NotificationPanel')
const NotificationPanel = lazy(() =>
  loadPanel().then((m) => ({ default: m.NotificationPanel })),
)
const preloadPanel = () => void loadPanel()

export function NotificationCenter() {
  useIdlePreload(preloadPanel)
  const activity = useActivityEvents()
  const approvals = useDeployApprovalsOptional('pending')
  const failed = useQuery({
    ...failedDeploysQueryOptions(),
    retry: false,
    refetchInterval: pollUnlessMissing(30_000),
  })
  const previews = useQuery({
    ...previewsOverviewQueryOptions(),
    retry: false,
    refetchInterval: pollUnlessMissing(30_000),
  })
  const attention = useAttentionItems()
  const inboxUnread = useInboxUnreadCount().data
  useEffect(() => {
    if (inboxUnread !== undefined) setAppBadge(inboxUnread)
  }, [inboxUnread])
  const { t: tInbox } = useTranslation('inbox', { useSuspense: false })
  const { t: tShell } = useTranslation('common', { useSuspense: false })
  const { ids, set } = useReadIds()
  const { isSnoozed } = useSnoozed()
  const [showSnoozed, setShowSnoozed] = useState(false)
  const full = buildNotifications({
    failedDeploys: failed.data,
    approvals: approvals.data,
    activity: activity.events,
    attention: attention.items,
    previews: previews.data?.previews,
    t: (key, o) => tInbox(key, { ...o, defaultValue: key }),
  })
  const snoozedSetup = full.filter((n) => n.snoozeId && isSnoozed(n.snoozeId))
  const list = showSnoozed
    ? full
    : full.filter((n) => !n.snoozeId || !isSnoozed(n.snoozeId))
  const unread = unreadCount(list, set)
  const groups = groupNotifications(list)

  return (
    <Popover>
      <PopoverTrigger
        render={
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="h-(--glinr-control-h) w-auto gap-1 rounded-full px-2"
            aria-label={
              unread > 0
                ? tShell('shell.notifications.unread', { count: unread })
                : tShell('shell.notifications.allRead')
            }
            title={tShell('shell.notifications.title')}
          />
        }
      >
        <BellGlassIcon size="1.4em" />
        {unread > 0 ? <CountBadge count={unread} tone="neutral" /> : null}
      </PopoverTrigger>
      <PopoverContent
        align="end"
        className="w-96 max-w-[calc(100vw-1rem)]"
        glass
      >
        <Suspense fallback={null}>
          <NotificationPanel
            list={list}
            incomplete={attention.incomplete}
            onRetry={attention.refresh}
            groups={groups}
            unread={unread}
            readIds={ids}
            readSet={set}
            snoozedCount={snoozedSetup.length}
            showSnoozed={showSnoozed}
            onToggleSnoozed={() => setShowSnoozed((v) => !v)}
            isSnoozed={isSnoozed}
          />
        </Suspense>
      </PopoverContent>
    </Popover>
  )
}
