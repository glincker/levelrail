import { LoadError } from '@/components/LoadError'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { topologyDependents } from '../../lib/topologyDependents'
import { installTopologyQueryOptions } from '../../queries/installTopology'

/** Names the other apps that need this one, before it is removed. */
export function AppDependentsNote({
  name,
  open,
}: {
  name: string
  open: boolean
}) {
  const { t } = useTranslation('common')
  const graph = useQuery({ ...installTopologyQueryOptions(), enabled: open })

  if (graph.isError) {
    return (
      <LoadError
        title={t('deleteApp.dependentsUnknown')}
        error={graph.error}
        onRetry={() => void graph.refetch()}
      />
    )
  }
  const nodes = new Map((graph.data?.nodes ?? []).map((n) => [n.id, n]))
  const apps = topologyDependents(nodes, graph.data?.edges ?? [], `app:${name}`)
    .filter((d) => d.node.kind === 'app')
    .map((d) => d.node.label)
  if (apps.length === 0) return null
  return (
    <p className="text-sm break-words text-destructive">
      {t('deleteApp.dependents', { apps: apps.join(', ') })}
    </p>
  )
}

// ref: e7590155a127
