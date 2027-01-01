import { useId, useState } from 'react'
import { FolderGlassIcon, GitBranchGlassIcon } from '@thesvg/ui-react'
import { CopyButton } from '@/components/ui/copy-button'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { formatDateTime } from '../../../lib/formatDate'
import {
  useCheckProxyRepo,
  useDisconnectProxyRepo,
  type ProxyRepo,
} from '../../../queries/proxyRepos'
import { FindingList } from './FindingList'
import { ReleaseList } from './ReleaseList'
import { reportMarkdown } from './reportMarkdown'
import { VerdictBadge } from './VerdictBadge'

// One sentence for what the last check means, so a skipped check never reads as a pass.
const FETCH_CODES = [
  'branch_not_found',
  'access_denied',
  'repository_not_found',
  'credential_unavailable',
]

function explain(repo: ProxyRepo): string {
  if (repo.last_error) {
    return FETCH_CODES.includes(repo.last_error)
      ? `explain.${repo.last_error}`
      : 'explain.fetchFailed'
  }
  if (!repo.latest) return 'explain.none'
  return `explain.${repo.latest.verdict}`
}

export function RepoCard({ repo }: { repo: ProxyRepo }) {
  const t = useUntypedNamespaceT('proxyRepos')
  const historyId = useId()
  const [history, setHistory] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const check = useCheckProxyRepo()
  const disconnect = useDisconnectProxyRepo()

  return (
    <li className="space-y-2 rounded-lg border border-border p-4">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="text-sm font-semibold">{repo.name}</h2>
        <VerdictBadge
          verdict={repo.last_error ? 'could_not_check' : repo.latest?.verdict}
        />
        <span className="text-xs text-muted-foreground">
          {repo.last_checked_at
            ? t('lastChecked', { time: formatDateTime(repo.last_checked_at) })
            : null}
        </span>
      </div>
      <p className="min-w-0 break-all font-mono text-xs text-muted-foreground">
        {repo.repo_url}
      </p>
      <p className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
        <span className="flex items-center gap-1">
          <GitBranchGlassIcon className="size-3.5" />
          {repo.branch}
        </span>
        <span className="flex items-center gap-1">
          <FolderGlassIcon className="size-3.5" />
          {repo.path || '.'}
        </span>
        <span>{repo.engine}</span>
      </p>
      <p className="text-sm">{t(explain(repo))}</p>
      {repo.latest && !repo.last_error ? (
        <FindingList findings={repo.latest.findings} />
      ) : null}
      {check.error ? (
        <p role="alert" className="text-sm text-tone-danger">
          {check.error.message}
        </p>
      ) : null}
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          size="sm"
          writeAction
          disabled={check.isPending}
          onClick={() => {
            check.mutate(repo.name)
          }}
        >
          {check.isPending ? t('checking') : t('checkNow')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="outline"
          aria-expanded={history}
          aria-controls={historyId}
          onClick={() => {
            setHistory((v) => !v)
          }}
        >
          {t('history')}
        </Button>
        {repo.latest && !repo.last_error ? (
          <CopyButton
            value={reportMarkdown(
              repo,
              repo.latest,
              t(`verdict.${repo.latest.verdict}`),
            )}
          >
            {t('copyForPr')}
          </CopyButton>
        ) : null}
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            setConfirming(true)
          }}
        >
          {t('disconnect')}
        </Button>
      </div>
      <div id={historyId}>
        {history ? <ReleaseList name={repo.name} /> : null}
      </div>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        tone="destructive"
        title={t('disconnectTitle', { name: repo.name })}
        consequences={[
          t('disconnectRemoves', { url: repo.repo_url }),
          t('disconnectKeeps'),
        ]}
        confirmLabel={t('disconnect')}
        pending={disconnect.isPending}
        error={disconnect.error?.message}
        onConfirm={() => {
          disconnect.mutate(repo.name, {
            onSuccess: () => {
              setConfirming(false)
            },
          })
        }}
      />
    </li>
  )
}

// ref: d8dd41f3c968
