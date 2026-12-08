import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { FileTextGlassIcon } from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'

const CLASS = buttonVariants({ variant: 'ghost', size: 'xs' })

/** Opens the log view of a deploy or pipeline run; renders nothing without a target. */
export function HubLogsLink({
  app,
  deployId,
  runId,
}: Readonly<{ app: string; deployId?: string; runId?: string }>) {
  const { t } = useTranslation('hub')
  const content = (
    <>
      <FileTextGlassIcon size="1.2em" aria-hidden="true" />
      {t('actions.logs')}
      <span className="sr-only">{app}</span>
    </>
  )
  if (runId) {
    return (
      <Link
        to="/apps/$name/pipelines/runs/$runId"
        params={{ name: app, runId }}
        className={CLASS}
      >
        {content}
      </Link>
    )
  }
  if (!deployId) return null
  return (
    <Link
      to="/apps/$name/deploys/$deployId/logs"
      params={{ name: app, deployId }}
      className={CLASS}
    >
      {content}
    </Link>
  )
}

// ref: 31c6ede3349f
