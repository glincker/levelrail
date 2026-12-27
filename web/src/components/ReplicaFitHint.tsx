import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { formatBytes } from '../lib/format'
import { useNodeCapacity } from '../queries/nodeCapacity'

/** Whether one more copy fits in the server's free memory; silent without a reading. */
export function ReplicaFitHint({
  nodeId,
  nodeName,
  needBytes,
  fromLimit,
}: Readonly<{
  nodeId: string
  nodeName: string
  needBytes: number
  /** False when needBytes is current use per copy, not the memory limit. */
  fromLimit: boolean
}>) {
  const { t } = useTranslation('resources', { keyPrefix: 'scale.fit' })
  const { data } = useNodeCapacity(nodeId)
  const memory = data?.has_reading
    ? data.status.metrics.find((m) => m.name === 'memory')
    : undefined
  if (!memory || memory.total <= 0) return null

  const short = memory.free < needBytes
  const values = {
    need: formatBytes(needBytes),
    free: formatBytes(memory.free),
    total: formatBytes(memory.total),
    node: nodeName,
  }
  const key = short
    ? fromLimit
      ? 'short'
      : 'shortUsed'
    : fromLimit
      ? 'ok'
      : 'okUsed'
  return (
    <p
      role="status"
      className={
        short ? 'text-sm text-tone-warning' : 'text-sm text-muted-foreground'
      }
    >
      {t(key, values)}{' '}
      {short ? (
        <Link
          to="/nodes/$id"
          params={{ id: nodeId }}
          className="font-medium underline"
        >
          {t('server')}
        </Link>
      ) : null}
    </p>
  )
}

// ref: 5b1d7ec0dea7
