import { useTranslation } from 'react-i18next'
import { useNavigate } from '@tanstack/react-router'
import { Timeline } from '@/components/kit'
import { useAppTimeline } from '../../queries/appTimeline'
import type { AppDetail } from '../../types/appDetail'
import type { ReconcileCondition } from '../../types/deploy'
import type { DeployAttempt } from '../../types/deployAttempt'
import { fallbackTimeline } from './timelineAdapter'
import { TIMELINE_MAX_ITEMS, toTimelineItems } from './timelineItems'

export function ActivityTimeline({
  app,
  attempts,
  conditions,
}: {
  app: AppDetail
  attempts: DeployAttempt[]
  conditions: ReconcileCondition[]
}) {
  const navigate = useNavigate()
  const { t } = useTranslation('appOverview')
  const timeline = useAppTimeline(app.name)
  const entries =
    timeline.data ??
    fallbackTimeline(attempts, app, conditions, TIMELINE_MAX_ITEMS)
  const items = toTimelineItems(entries, (deployId) => {
    void navigate({
      to: '/apps/$name/deploys/$deployId/logs',
      params: { name: app.name, deployId },
    })
  })

  return (
    <Timeline
      items={items}
      loading={timeline.isPending}
      emptyLabel={t('activityEmpty')}
    />
  )
}
