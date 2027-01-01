import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import type { BackupCoverage } from '../../../types/backupCoverage'
import { BackupsEmptyState } from '../../empty/BackupsEmptyState'
import { CoverageList } from '../CoverageList'
import { BackupVerdict } from './BackupVerdict'
import { DestinationMap } from './DestinationMap'
import { NextActions } from './NextActions'

export function TodayTab({
  data,
  onNeedTarget,
  onSettings,
}: {
  data: BackupCoverage
  onNeedTarget: () => void
  onSettings: () => void
}) {
  const { t } = useTranslation('backups')
  const empty = data.resources.length === 0
  return (
    <div className="space-y-3">
      {data.repository_problems?.map((problem) => (
        <Alert key={problem.target_id} variant="destructive">
          <AlertDescription>
            {t('repositoryCheckFailed', {
              name:
                data.targets.find((x) => x.id === problem.target_id)?.name ??
                problem.target_id,
              error: problem.error,
            })}
          </AlertDescription>
        </Alert>
      ))}
      {empty ? null : <BackupVerdict rows={data.resources} />}
      <div className="grid items-start gap-3 lg:grid-cols-[minmax(0,1fr)_minmax(18rem,24rem)]">
        <div className="order-1 lg:col-start-2 lg:row-start-1">
          <NextActions
            data={data}
            onNeedTarget={onNeedTarget}
            onSettings={onSettings}
          />
        </div>
        <div className="order-2 min-w-0 lg:col-start-1 lg:row-span-2 lg:row-start-1">
          {empty ? (
            <>
              <h2 id="readiness-title" className="sr-only">
                {t('readiness.title')}
              </h2>
              <BackupsEmptyState total={0} />
            </>
          ) : (
            <CoverageList
              rows={data.resources}
              targets={data.targets}
              onNeedTarget={onNeedTarget}
            />
          )}
        </div>
        <div className="order-3 lg:col-start-2 lg:row-start-2">
          <DestinationMap data={data} />
        </div>
      </div>
    </div>
  )
}

// ref: 02a6453d83dd
