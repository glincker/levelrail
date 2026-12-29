import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CloudGlassIcon, ServerGlassIcon } from '@thesvg/ui-react'
import { ApiError } from '../lib/apiError'
import { LoadError } from './LoadError'
import { LiftCheck } from './ui/lift-check'
import { useNodeListOptional } from '../queries/nodes'
import { ConnectHostedDialog } from './ConnectHostedDialog'

const OPTION =
  'glinr-lift flex min-h-14 min-w-0 flex-1 flex-col items-start justify-center gap-0.5 px-3 py-2 text-left text-sm text-pretty disabled:cursor-not-allowed disabled:opacity-60'

// First step of the create flow: where the database runs. Only real choices
// are enabled; cloud stays disabled until a cloud connection can provision.
export function DatabaseWhereItRuns() {
  const { t } = useTranslation('databases')
  const nodesQuery = useNodeListOptional()
  const nodes = nodesQuery.data ?? []
  // No permission to list servers is not a failed load: keep "this server".
  const nodesFailed =
    nodesQuery.isLoadingError &&
    !(nodesQuery.error instanceof ApiError && nodesQuery.error.status === 403)
  const multiNode = nodes.length > 1
  const [where, setWhere] = useState<'local' | 'node'>('local')
  const groupId = useId()
  return (
    <div className="flex flex-col gap-2">
      <h3 id={groupId} className="text-sm font-medium">
        {t('where.title')}
      </h3>
      {nodesFailed ? (
        <LoadError
          error={nodesQuery.error}
          onRetry={() => void nodesQuery.refetch()}
        />
      ) : null}
      <div
        role="radiogroup"
        aria-labelledby={groupId}
        className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-4"
      >
        <button
          type="button"
          role="radio"
          aria-checked={where === 'local'}
          className={OPTION}
          data-selected={where === 'local'}
          onClick={() => {
            setWhere('local')
          }}
        >
          {where === 'local' ? <LiftCheck /> : null}
          <span className="flex items-center gap-1.5 font-medium">
            <ServerGlassIcon size="1.2em" aria-hidden="true" />
            {t('where.local')}
          </span>
          <span className="text-xs text-muted-foreground">
            {t('where.localHint')}
          </span>
        </button>
        <button
          type="button"
          role="radio"
          aria-checked={where === 'node'}
          disabled={!multiNode}
          className={OPTION}
          data-selected={where === 'node'}
          onClick={() => {
            setWhere('node')
          }}
        >
          {where === 'node' ? <LiftCheck /> : null}
          <span className="flex items-center gap-1.5 font-medium">
            <ServerGlassIcon size="1.2em" aria-hidden="true" />
            {t('where.node')}
          </span>
          <span className="text-xs text-muted-foreground">
            {multiNode
              ? t('where.nodeHint', { count: nodes.length })
              : t('where.nodeNone')}
          </span>
        </button>
        <button
          type="button"
          role="radio"
          aria-checked={false}
          disabled
          className={OPTION}
        >
          <span className="flex items-center gap-1.5 font-medium">
            <CloudGlassIcon size="1.2em" aria-hidden="true" />
            {t('where.cloud')}
          </span>
          <span className="text-xs text-muted-foreground">
            {t('where.cloudSoon')}
          </span>
        </button>
        <div className={OPTION}>
          <span className="flex items-center gap-1.5 font-medium">
            <CloudGlassIcon size="1.2em" aria-hidden="true" />
            {t('where.hosted')}
          </span>
          <ConnectHostedDialog compact />
        </div>
      </div>
      {where === 'node' && multiNode ? (
        <p className="text-xs text-muted-foreground">{t('where.nodeNext')}</p>
      ) : null}
    </div>
  )
}
