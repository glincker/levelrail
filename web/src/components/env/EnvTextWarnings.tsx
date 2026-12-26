import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { parseEnvReport, repeatedKeys } from '../../lib/envParse'

// Says what parsing would drop. Line numbers and names only, never values.
export function EnvTextWarnings({ text }: Readonly<{ text: string }>) {
  const { t } = useTranslation('appSetup')
  const { skipped, repeated } = useMemo(() => {
    const report = parseEnvReport(text)
    return {
      skipped: report.skipped,
      repeated: repeatedKeys(report.entries),
    }
  }, [text])
  if (skipped.length === 0 && repeated.length === 0) return null
  return (
    <div role="status" className="space-y-1 text-xs">
      {skipped.length > 0 ? (
        <p className="text-destructive">
          {t('envRows.skipped', {
            count: skipped.length,
            lines: skipped.join(', '),
          })}
        </p>
      ) : null}
      {repeated.length > 0 ? (
        <p className="text-warning">
          {t('envRows.repeated', {
            count: repeated.length,
            keys: repeated.join(', '),
          })}
        </p>
      ) : null}
    </div>
  )
}

// ref: 19d320cf860d
