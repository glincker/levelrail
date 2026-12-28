import { useRouter } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { LazyCleanUpDockerDialog } from '@/components/LazyCleanUpDockerDialog'
import { LOCAL_NODE_ID } from '@/components/nodes/localNodeRow'
import { Button } from '@/components/ui/button'
import type { FixActionProps } from './shared'

const DISK_CAUSES = new Set(['disk', 'inodes'])

// The cleanup dialog prunes this server only, and shows what goes before it runs.
export function NodeCapacityAction({ feed }: FixActionProps) {
  const { t } = useTranslation('statusFix')
  const router = useRouter()
  const id = feed.params?.node_id
  if (!id) return null
  if (id === LOCAL_NODE_ID && DISK_CAUSES.has(feed.params?.cause ?? '')) {
    return <LazyCleanUpDockerDialog />
  }
  return (
    <Button
      size="sm"
      aria-label={t('capacity.label', { name: feed.subject })}
      onClick={() => {
        router.history.push(`/nodes/${encodeURIComponent(id)}`)
      }}
    >
      {t('capacity.open')}
    </Button>
  )
}

// ref: 3d3708edce2d
