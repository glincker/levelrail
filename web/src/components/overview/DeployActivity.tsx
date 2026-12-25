import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { buttonVariants } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { SegmentedControl } from '@/components/ui/segmented-control'
import type { AppDetail } from '../../types/appDetail'
import type { ReconcileCondition } from '../../types/deploy'
import type { DeployAttempt } from '../../types/deployAttempt'
import { ActivityTimeline } from './ActivityTimeline'
import { AppDeploys } from './AppDeploys'

type View = 'deploys' | 'activity'

/** One card for what shipped and what changed; static sites list deploys in the hero already. */
export function DeployActivity({
  app,
  attempts,
  conditions,
  appDown = false,
  activityOnly = false,
  onDeploy,
}: Readonly<{
  app: AppDetail
  attempts: DeployAttempt[]
  conditions: ReconcileCondition[]
  appDown?: boolean
  activityOnly?: boolean
  onDeploy: () => void
}>) {
  const { t } = useTranslation('appOverview')
  const [picked, setPicked] = useState<View>('deploys')
  const view: View = activityOnly ? 'activity' : picked
  const title = activityOnly ? t('activityTitle') : t('deployActivity.title')
  return (
    <Card size="sm">
      <CardContent className="space-y-2">
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="mr-auto text-sm font-semibold">{title}</h2>
          {activityOnly ? null : (
            <SegmentedControl<View>
              aria-label={title}
              value={view}
              onValueChange={setPicked}
              options={[
                { value: 'deploys', label: t('deploys.title') },
                { value: 'activity', label: t('activityTitle') },
              ]}
            />
          )}
          <Link
            to="/apps/$name/deploys"
            params={{ name: app.name }}
            className={buttonVariants({ variant: 'ghost', size: 'xs' })}
          >
            {view === 'deploys' ? t('deploys.viewAll') : t('activityViewAll')}
          </Link>
        </div>
        {view === 'deploys' ? (
          <AppDeploys
            name={app.name}
            attempts={attempts}
            appDown={appDown}
            onDeploy={onDeploy}
          />
        ) : (
          <ActivityTimeline
            app={app}
            attempts={attempts}
            conditions={conditions}
          />
        )}
      </CardContent>
    </Card>
  )
}
