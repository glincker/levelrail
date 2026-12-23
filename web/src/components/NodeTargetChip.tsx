import { useTranslation } from 'react-i18next'
import { ServerGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Skeleton } from '@/components/ui/skeleton'
import type { NodeParam } from '../hooks/useNodeParam'

/** "Deploying to X" chip shared by every new-app path that takes a node link param. */
export function NodeTargetChip({ target }: { target: NodeParam }) {
  const { t } = useTranslation('nodePlugins')
  const { t: tc } = useTranslation('common')
  if (target.status === 'loading') {
    return (
      <div role="status" aria-label={tc('cardSkeleton.loading')}>
        <Skeleton className="h-5 w-32" />
      </div>
    )
  }
  if (target.status !== 'ready') return null
  return (
    <Badge variant="info" className="w-fit">
      <ServerGlassIcon aria-hidden="true" />
      {t('done.deployingTo', { name: target.node.name })}
    </Badge>
  )
}

// ref: 22ed0916cdad
