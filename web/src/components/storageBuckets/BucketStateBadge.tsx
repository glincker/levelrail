import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import type { StorageBucket } from '../../types/storageBuckets'

const STATE_LABEL = {
  pending: 'builtin.statePending',
  ready: 'builtin.stateReady',
  failed: 'builtin.stateFailed',
  deleting: 'builtin.stateDeleting',
} as const

/** BucketStateBadge shows a built-in bucket's state; external buckets have none. */
export function BucketStateBadge({
  bucket,
}: Readonly<{ bucket: StorageBucket }>) {
  const { t } = useTranslation('storageBuckets')
  if (!bucket.state) return null
  return (
    <Badge variant={bucket.state === 'failed' ? 'destructive' : 'outline'}>
      {t(STATE_LABEL[bucket.state])}
    </Badge>
  )
}

// ref: ea9ea3083171
