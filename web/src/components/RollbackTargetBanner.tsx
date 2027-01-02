import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Banner } from '@/components/ui/banner'
import { useRollbackTargets } from '../queries/deployGate'
import { RollbackUnavailable } from './RollbackUnavailable'

/** RollbackTargetBanner warns when the newest release a rollback would reach has lost its image. */
export function RollbackTargetBanner({ appName }: { appName: string }) {
  const { t } = useTranslation('deploySafety')
  const { data, isError, refetch } = useRollbackTargets(appName)
  if (isError && !data) {
    return <RollbackUnavailable onRetry={() => void refetch()} />
  }
  const newest = data?.find((item) => !item.live)
  if (newest?.state !== 'gone') return null
  return (
    <Banner
      variant="warning"
      title={t('rollbackImage.bannerTitle')}
      action={
        <Link
          to="/apps/$name/deploys/$deployId/logs"
          params={{ name: appName, deployId: newest.deploy_id }}
          className="text-sm font-medium underline"
        >
          {t('rollbackImage.bannerAction')}
        </Link>
      }
    >
      <p>{t('rollbackImage.bannerBody')}</p>
    </Banner>
  )
}

// ref: 4feea10433a7
