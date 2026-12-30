import { useTranslation } from 'react-i18next'
import { checkEnvValue } from '../../lib/envValueChecks'
import { Button } from '@/components/ui/button'

interface EnvValueWarningProps {
  envKey: string
  value: string
  appPort?: number
  onClean: (next: string) => void
}

/** EnvValueWarning is the one advisory line under a row. It never prints the value. */
export function EnvValueWarning({
  envKey,
  value,
  appPort,
  onClean,
}: Readonly<EnvValueWarningProps>) {
  const { t } = useTranslation('envEditor')
  const warning = checkEnvValue(envKey, value, appPort)
  if (!warning) return null
  const { cleaned } = warning
  return (
    <p
      role="status"
      className="mt-1 flex flex-wrap items-center gap-2 text-xs text-warning"
    >
      <span>{t(`check.${warning.code}`, { port: appPort })}</span>
      {cleaned === undefined ? null : (
        <Button
          type="button"
          variant="outline"
          size="xs"
          onClick={() => {
            onClean(cleaned)
          }}
        >
          {t(warning.code === 'url_unencoded' ? 'check.encode' : 'check.clean')}
        </Button>
      )}
    </p>
  )
}

// ref: 1443ed6e970c
