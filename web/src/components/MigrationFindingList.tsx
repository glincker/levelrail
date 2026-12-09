import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import type { MigrationFinding } from '@/lib/migrationFindings'

export function MigrationFindingList({
  findings,
}: {
  findings: MigrationFinding[]
}) {
  const { t } = useTranslation('migrationSafety')
  return (
    <ul className="space-y-2">
      {findings.map((f, i) => (
        <li
          key={`${f.kind}-${String(i)}`}
          className="space-y-1 rounded-md border border-border p-2 text-sm"
        >
          <div className="flex flex-wrap items-center gap-2">
            <Badge
              variant={f.severity === 'critical' ? 'destructive' : 'warning'}
            >
              {t(
                f.severity === 'critical'
                  ? 'severity.critical'
                  : 'severity.warn',
              )}
            </Badge>
            <code className="font-mono text-xs break-all">
              {[f.kind, f.object].filter(Boolean).join(' ')}
            </code>
            {f.line ? (
              <span className="text-xs text-muted-foreground">
                {t('line', { line: f.line })}
              </span>
            ) : null}
          </div>
          <p>{f.message}</p>
          {f.safer ? (
            <p className="text-muted-foreground">
              {t('safer', { safer: f.safer })}
            </p>
          ) : null}
        </li>
      ))}
    </ul>
  )
}

// ref: cf98fa202ee7
