import { Link } from '@tanstack/react-router'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import type { Run } from './types'

const SHORT_SHA = 7

// What an approver is asked to release: every change, its commit range and migration warning.
export function ApprovalSummary({ run }: Readonly<{ run: Run }>) {
  const t = useUntypedNamespaceT('releaseGroups')
  return (
    <div className="space-y-1 rounded-md border p-3 text-xs" role="status">
      <p className="font-medium">{t('waiting')}</p>
      <ul className="space-y-1">
        {run.steps.map((s) => (
          <li key={s.app}>
            <span className="font-medium">{s.app}</span>{' '}
            <span className="font-mono text-muted-foreground">
              {s.commit_sha
                ? `${s.previous_commit_sha?.slice(0, SHORT_SHA) ?? '?'} .. ${s.commit_sha.slice(0, SHORT_SHA)}`
                : s.image}
            </span>
            {s.needs_approval ? (
              <span className="ml-2">
                {s.approved ? t('approved') : t('needsApproval')}
              </span>
            ) : null}
            {s.warnings ? (
              <p className="text-destructive">{s.warnings}</p>
            ) : null}
          </li>
        ))}
      </ul>
      <Link to="/approvals" className="underline underline-offset-2">
        {t('openApprovals')}
      </Link>
    </div>
  )
}

// ref: 0ebf3cd74e6e
