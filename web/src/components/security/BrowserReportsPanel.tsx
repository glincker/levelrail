import { useTranslation } from 'react-i18next'
import { LoadError } from '@/components/LoadError'
import { useCspReports } from '../../queries/cspReports'

export function BrowserReportsPanel() {
  const { t } = useTranslation('security')
  const { data, error, isPending, refetch } = useCspReports()

  return (
    <div className="space-y-3">
      <p className="text-sm text-muted-foreground">{t('reports.hint')}</p>
      {error ? (
        <LoadError
          title={t('reports.failed')}
          error={error}
          onRetry={() => void refetch()}
        />
      ) : null}
      {isPending ? (
        <p className="text-sm text-muted-foreground">{t('reports.loading')}</p>
      ) : null}
      {data && data.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('reports.empty')}</p>
      ) : null}
      {data && data.length > 0 ? (
        <div className="overflow-x-auto rounded-xl border border-border">
          <table className="w-full text-sm">
            <thead className="text-left text-muted-foreground">
              <tr>
                <th className="px-3 py-2 font-medium">
                  {t('reports.directive')}
                </th>
                <th className="px-3 py-2 font-medium">
                  {t('reports.blocked')}
                </th>
                <th className="px-3 py-2 text-right font-medium">
                  {t('reports.count')}
                </th>
              </tr>
            </thead>
            <tbody>
              {data.map((r) => (
                <tr
                  key={`${r.directive} ${r.blocked}`}
                  className="border-t border-border"
                >
                  <td className="px-3 py-1.5 font-mono">{r.directive}</td>
                  <td className="px-3 py-1.5 font-mono break-all">
                    {r.blocked}
                  </td>
                  <td className="px-3 py-1.5 text-right tabular-nums">
                    {r.count}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : null}
    </div>
  )
}

// ref: 940201dbc2af
