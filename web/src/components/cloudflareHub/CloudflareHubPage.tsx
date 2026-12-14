import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CloudCheckGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { ApiError } from '../../lib/apiError'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useCloudflareHub } from '../../queries/cloudflareHub'
import { PageTemplate } from '../shell/PageTemplate'
import { ConnectForm } from './ConnectForm'
import { ConnectSteps } from './ConnectSteps'
import { FeatureMatrix } from './FeatureMatrix'
import { TokenCard } from './TokenCard'

export function CloudflareHubPage() {
  const { t } = useTranslation('cloudflareHub')
  const isRoot = useIsRoot()
  const hub = useCloudflareHub()
  const [replacing, setReplacing] = useState(false)
  const icon = <CloudCheckGlassIcon className="size-6" />
  const unavailable = hub.error instanceof ApiError && hub.error.status === 501

  return (
    <PageTemplate
      icon={icon}
      title={t('title')}
      description={t('description')}
      width="wide"
    >
      {!isRoot ? (
        <Badge variant="muted" className="w-fit">
          {t('rootOnly')}
        </Badge>
      ) : null}
      {hub.isPending ? (
        <TableSkeleton columnCount={3} />
      ) : unavailable ? (
        <EmptyState
          icon={icon}
          title={t('unavailableTitle')}
          description={t('unavailableBody')}
        />
      ) : hub.isError ? (
        <EmptyState
          kind="error"
          icon={icon}
          title={t('error')}
          description={hub.error.message}
        />
      ) : (
        <div className="grid gap-4">
          {hub.data.connected && hub.data.check ? (
            <>
              <TokenCard
                check={hub.data.check}
                canWrite={isRoot}
                onReplace={() => setReplacing(true)}
              />
              {replacing ? (
                <ConnectForm
                  tokenUrl={hub.data.help.token_url}
                  disabled={!isRoot}
                  replacing
                  onDone={() => setReplacing(false)}
                />
              ) : null}
              <section className="grid gap-2">
                <h2 className="text-sm font-medium">{t('matrixTitle')}</h2>
                <FeatureMatrix features={hub.data.check.features} />
                {hub.data.check.permissions_readable ? null : (
                  <p className="text-xs text-muted-foreground">
                    {t('probeNote')}
                  </p>
                )}
              </section>
            </>
          ) : (
            <ConnectSteps
              tokenUrl={hub.data.help.token_url}
              disabled={!isRoot}
              permissions={hub.data.help.recommended_permissions}
            />
          )}
        </div>
      )}
    </PageTemplate>
  )
}

// ref: 639f24b39040
