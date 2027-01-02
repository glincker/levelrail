import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { isHiddenError } from '../lib/attentionIncomplete'
import { buildInboxEntries, type InboxEntry } from '../lib/inboxEntries'
import { pollUnlessMissing } from '../lib/pollUnlessMissing'
import { attentionFeedQueryOptions } from './attentionFeed'
import { deployApprovalListQueryOptions } from './deployApprovals'
import { failedDeploysQueryOptions } from './failedDeploys'
import { previewsOverviewQueryOptions } from './previewsOverview'
import { selfUpgradeAttemptsQueryOptions } from './selfUpgrade'
import { signInRequestsQueryOptions } from './signIn'
import { useInbox, useInboxState } from './inbox'

// Each source is optional: a forbidden or failing endpoint drops only its own rows.
export function useInboxEntries(archived = false): {
  entries: InboxEntry[]
  isPending: boolean
  hasMore: boolean
  loadMore: () => void
  // The first failure that is not a hidden source; allFailed when nothing was read.
  error: Error | null
  allFailed: boolean
  refetch: () => void
} {
  const { t } = useTranslation('inbox', { useSuspense: false })
  const opts = {
    retry: false,
    refetchInterval: pollUnlessMissing(30_000, 'deploys'),
  }
  const alerts = useInbox(false, archived)
  const state = useInboxState()
  const failed = useQuery({ ...failedDeploysQueryOptions(), ...opts })
  const approvals = useQuery({
    ...deployApprovalListQueryOptions('pending'),
    ...opts,
  })
  const previews = useQuery({ ...previewsOverviewQueryOptions(), ...opts })
  const signIns = useQuery({ ...signInRequestsQueryOptions(), ...opts })
  const feed = useQuery({ ...attentionFeedQueryOptions(), ...opts })
  const upgrades = useQuery({
    ...selfUpgradeAttemptsQueryOptions(false),
    ...opts,
  })
  const entries = buildInboxEntries({
    alerts: alerts.data?.pages.flat(),
    failedDeploys: failed.data,
    approvals: approvals.data,
    signIns: signIns.data?.approvals,
    feed: feed.data,
    upgrades: upgrades.data,
    previews: previews.data?.previews,
    state: state.data,
    t: (key, o) => t(key, { ...o, defaultValue: key }),
  })
  const sources = [alerts, failed, approvals, previews, signIns, feed, upgrades]
  const broken = sources.filter(
    (q) => q.error !== null && !isHiddenError(q.error),
  )
  return {
    error: broken[0]?.error ?? null,
    allFailed: broken.length > 0 && sources.every((q) => q.isError),
    refetch: () => {
      for (const q of [...sources, state]) void q.refetch()
    },
    entries,
    isPending: alerts.isPending && state.isPending,
    hasMore: alerts.hasNextPage,
    loadMore: () => {
      if (!alerts.isFetchingNextPage) void alerts.fetchNextPage()
    },
  }
}
