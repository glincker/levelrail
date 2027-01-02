import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import type { ProxyRelease } from '../../../queries/proxyRepos'
import { FindingList } from './FindingList'
import { VerdictBadge } from './VerdictBadge'

const STAND_IN = /these names were not resolved: (.+)/

// The outcome of this run only: never a verdict left over from an earlier commit.
export function CheckResult({
  release,
  pending,
  error,
}: {
  release?: ProxyRelease
  pending: boolean
  error?: string
}) {
  const t = useUntypedNamespaceT('proxyRepos')
  if (pending) {
    return (
      <p role="status" className="text-sm">
        {t('checking')}
      </p>
    )
  }
  if (error) {
    return (
      <div role="alert" className="space-y-1 text-sm">
        <p className="text-tone-danger">{error}</p>
        <p className="text-muted-foreground">{t('connectedButNotChecked')}</p>
      </div>
    )
  }
  if (!release) return null
  const standIns = STAND_IN.exec(release.output)?.[1]
  return (
    <div role="status" className="space-y-2">
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <VerdictBadge verdict={release.verdict} />
        <span className="font-mono">{release.commit.slice(0, 8)}</span>
      </div>
      <p className="text-sm">{t(`explain.${release.verdict}`)}</p>
      {standIns ? (
        <p className="text-xs text-muted-foreground">
          {t('standIns', { names: standIns })}
        </p>
      ) : null}
      <FindingList findings={release.findings} />
    </div>
  )
}

// ref: 1cb2f50ae45c
