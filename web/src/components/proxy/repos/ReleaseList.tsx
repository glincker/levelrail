import { cn } from '@/lib/utils'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { formatDateTime } from '../../../lib/formatDate'
import {
  useProxyReleases,
  type ProxyVerdict,
} from '../../../queries/proxyRepos'
import { LoadError } from '../../LoadError'
import { FindingList } from './FindingList'
import { VerdictBadge } from './VerdictBadge'

const DOT: Record<ProxyVerdict, string> = {
  passed: 'bg-tone-success',
  failed: 'bg-tone-danger',
  could_not_check: 'bg-tone-warning',
}

export function ReleaseList({ name }: { name: string }) {
  const t = useUntypedNamespaceT('proxyRepos')
  const { data, error, refetch } = useProxyReleases(name)
  if (error) {
    return <LoadError error={error} onRetry={() => void refetch()} />
  }
  if (!data) return <p className="text-sm">{t('loading')}</p>
  if (data.length === 0) {
    return <p className="text-sm text-muted-foreground">{t('noHistory')}</p>
  }
  return (
    <ol className="ml-1 border-l border-border pt-1" aria-label={t('history')}>
      {data.map((r) => (
        <li key={r.id} className="relative space-y-1 pb-3 pl-4 last:pb-0">
          <span
            aria-hidden="true"
            className={cn(
              'absolute top-1.5 -left-[5px] size-2.5 rounded-full',
              DOT[r.verdict],
            )}
          />
          <div className="flex flex-wrap items-center gap-2 text-sm">
            <VerdictBadge verdict={r.verdict} />
            <span className="font-mono">{r.commit.slice(0, 8)}</span>
            {r.author ? <span>{r.author}</span> : null}
            <span className="text-muted-foreground">
              {t(`trigger.${r.trigger}`)}
              {' · '}
              {formatDateTime(r.created_at)}
            </span>
          </div>
          <FindingList findings={r.findings} />
          {r.output ? (
            <details className="text-xs">
              <summary className="cursor-pointer text-muted-foreground">
                {t('rawOutput')}
              </summary>
              <pre className="mt-1 max-h-48 overflow-auto rounded-md border border-border bg-muted/40 p-2 font-mono whitespace-pre-wrap">
                {r.output}
              </pre>
            </details>
          ) : null}
        </li>
      ))}
    </ol>
  )
}

// ref: 0b54b9e54d54
