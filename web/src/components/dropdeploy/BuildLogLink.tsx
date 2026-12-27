import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

/** The build log of the deploy a publish just started. */
export function BuildLogLink({
  appName,
  deployId,
}: {
  appName: string
  deployId: string
}) {
  const { t } = useTranslation('newApp')
  return (
    <Link
      to="/apps/$name/deploys/$deployId/logs"
      params={{ name: appName, deployId }}
      className="ml-1 font-medium underline underline-offset-4"
    >
      {t('buildLog')}
    </Link>
  )
}

// ref: 71dc4681b3c0
