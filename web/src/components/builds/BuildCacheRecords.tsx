import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Summary } from '@/components/ui/summary'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { RelativeTime } from '@/components/kit'
import type { BuildCacheRecord } from '../../queries/buildCenter'
import { sizeLabel } from './buildFormat'

// The API sends records largest first, so the head of the list is what to look at.
const SHOWN = 10

export function BuildCacheRecords({
  records,
}: {
  records: BuildCacheRecord[]
}) {
  const { t } = useTranslation('buildCenter')
  if (records.length === 0) return null

  return (
    <details className="rounded-lg border border-border px-3 py-2">
      <Summary className="text-sm font-medium text-foreground">
        {t('cache.largest')}
      </Summary>
      <ul className="mt-2 divide-y divide-border">
        {records.slice(0, SHOWN).map((r) => (
          <li
            key={r.id}
            className="flex flex-wrap items-center gap-x-3 gap-y-1 py-1.5 text-sm"
          >
            <span className="min-w-0 flex-1 basis-48">
              <TruncatedText
                text={r.description || r.id}
                className="font-mono text-xs"
              />
            </span>
            {r.in_use ? (
              <Badge variant="muted">{t('cache.inUse')}</Badge>
            ) : null}
            {r.last_used_at ? (
              <span className="text-xs text-muted-foreground">
                <RelativeTime at={r.last_used_at} />
              </span>
            ) : null}
            <span className="w-20 text-right tabular-nums">
              {sizeLabel(r.size_bytes)}
            </span>
          </li>
        ))}
      </ul>
    </details>
  )
}

// ref: 7143a3d0e46d
