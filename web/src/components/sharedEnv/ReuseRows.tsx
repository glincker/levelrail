import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { TruncatedText } from '@/components/ui/TruncatedText'
import type { ReuseRow } from '../../queries/secretReuse'
import { SharedSecretRotation } from '../env/SharedSecretRotation'
import { useReuseReason } from './reuseReason'

/** One line per copy: which app, which name, what happens to it and why. */
export function ReuseRows({ rows }: { rows: ReuseRow[] }) {
  const { t } = useTranslation('secretReuse')
  const reason = useReuseReason()
  return (
    <ul className="divide-y text-sm">
      {rows.map((row) => (
        <li
          key={`${row.shared?.id ?? row.app}:${row.key}`}
          className="flex flex-wrap items-center justify-between gap-2 py-2"
        >
          <div className="min-w-0 flex-1">
            <TruncatedText
              text={
                row.shared
                  ? t(`shareDialog.${row.shared.kind}`, {
                      name: row.shared_name,
                    })
                  : row.app
              }
              className="font-medium"
            />
            <TruncatedText
              text={row.key}
              className="font-mono text-xs text-muted-foreground"
            />
            {row.reason ? (
              <p className="text-xs text-muted-foreground">
                {reason(row.reason)}
              </p>
            ) : null}
            {row.needs_approval ? (
              <p className="text-xs text-muted-foreground">
                {t('needsApproval')}
              </p>
            ) : null}
          </div>
          {row.shared ? (
            <SharedSecretRotation
              scope={row.shared.kind}
              id={row.shared.id}
              secretKey={row.key}
            />
          ) : null}
          <Badge variant={row.status === 'failed' ? 'destructive' : 'outline'}>
            {t(`status.${row.status}`)}
          </Badge>
        </li>
      ))}
    </ul>
  )
}

// ref: 0925dd74184c
