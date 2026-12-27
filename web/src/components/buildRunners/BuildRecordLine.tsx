import { useTranslation } from 'react-i18next'
import { useAbilities } from '@/hooks/useAbilities'
import { formatDateTime } from '@/lib/formatDate'
import { useBuildRecord } from '../../queries/buildRecord'

export function BuildRecordLine({
  deployId,
  runnerName,
}: Readonly<{ deployId: string; runnerName?: string }>) {
  const { t } = useTranslation('buildRecord')
  const { can } = useAbilities()
  const { data, error } = useBuildRecord(deployId, can('read'))

  if (error) {
    return <p className="text-sm text-tone-warning">{error.message}</p>
  }
  if (!data) return null

  const fields = [
    ['digest', data.claims.digest],
    ['source', data.claims.source_ref],
    ['trust', data.claims.builder_trust],
    ['key', data.key_id],
    ['signature', data.signature],
    ['signedAt', formatDateTime(new Date(data.created_at))],
  ] as const

  return (
    <details className="text-sm text-muted-foreground">
      <summary className="cursor-pointer">
        {t('builtOnSigned', {
          runner: runnerName || data.claims.builder_node_id,
        })}
      </summary>
      <dl className="mt-1 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
        {fields.map(([key, value]) =>
          value ? (
            <div key={key} className="contents">
              <dt>{t(key)}</dt>
              <dd className="font-mono break-all text-foreground">{value}</dd>
            </div>
          ) : null,
        )}
      </dl>
    </details>
  )
}

// ref: 80f7a16d1874
