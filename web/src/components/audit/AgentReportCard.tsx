import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { fetchAgentReport } from '../../queries/agentReport'

const COUNTS = ['changes', 'held', 'refused', 'failed', 'undone'] as const

// Stays silent while loading or on failure: the activity list below reports those.
export function AgentReportCard() {
  const { t } = useTranslation('auditLog')
  const report = useQuery({
    queryKey: ['agent-report'],
    queryFn: fetchAgentReport,
    retry: false,
  })
  const agents = report.data?.agents ?? []
  if (agents.length === 0) return null
  const title = t('agentActivity.report.title', { days: report.data?.days })
  return (
    <section
      aria-label={title}
      className="overflow-x-auto rounded-lg border border-border p-3"
    >
      <h3 className="text-sm font-medium text-foreground">{title}</h3>
      <table className="mt-2 w-full text-sm">
        <thead>
          <tr className="text-muted-foreground">
            <th scope="col" className="py-1 text-left font-normal">
              {t('agentActivity.report.agent')}
            </th>
            {COUNTS.map((key) => (
              <th
                key={key}
                scope="col"
                className="px-2 py-1 text-right font-normal"
              >
                {t(`agentActivity.report.${key}`)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {agents.map((a) => (
            <tr key={a.agent} className="border-t border-border">
              <th scope="row" className="py-1 text-left font-medium">
                {a.agent}
                <span className="block text-xs font-normal text-muted-foreground">
                  {a.targets?.join(', ')}
                </span>
              </th>
              {COUNTS.map((key) => (
                <td key={key} className="px-2 py-1 text-right tabular-nums">
                  {a[key]}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      {report.data?.truncated ? (
        <p className="mt-2 text-xs text-muted-foreground">
          {t('agentActivity.report.truncated')}
        </p>
      ) : null}
    </section>
  )
}

// ref: 9a0843b6e7a5
