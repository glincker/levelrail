import { Link } from '@tanstack/react-router'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { ApprovalSummary } from './ApprovalSummary'
import type { Run, RunStep } from './types'

function logId(step: RunStep) {
  return (
    step.attempt_id ?? (step.status === 'failed' ? step.build_id : undefined)
  )
}

export function RunDetail({ run }: Readonly<{ run: Run }>) {
  const t = useUntypedNamespaceT('releaseGroups')
  if (run.status === 'waiting_approval') return <ApprovalSummary run={run} />
  return (
    <ul className="space-y-0.5 text-xs">
      {run.steps.map((s) => {
        const id = logId(s)
        return (
          <li key={s.app} className={s.error ? 'text-destructive' : ''}>
            <span className="font-medium">{s.app}</span> {t(`step.${s.status}`)}{' '}
            <span className="font-mono text-muted-foreground">
              {s.ref ? `${s.ref} ${s.image}` : s.image}
            </span>{' '}
            {s.error}{' '}
            {id ? (
              <Link
                to="/apps/$name/deploys/$deployId/logs"
                params={{ name: s.app, deployId: id }}
                className="underline underline-offset-2"
              >
                {t('logs')}
              </Link>
            ) : null}
          </li>
        )
      })}
    </ul>
  )
}

// ref: de8e1116292e
