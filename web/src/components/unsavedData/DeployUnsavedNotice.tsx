import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { useUnsavedData } from '../../queries/unsavedData'
import { sizeText, whereText } from './unsavedText'

/** One line before a deploy that would delete files. Silent when none are known. */
export default function DeployUnsavedNotice({ appName }: { appName: string }) {
  const { t } = useTranslation('unsavedData')
  const { data } = useUnsavedData(appName)
  if (data?.status !== 'found') return null
  const all = [...(data.folders ?? []), ...(data.blocked ?? [])]
  return (
    <p role="note" className="flex items-start gap-2 text-sm">
      <TriangleAlertGlassIcon
        aria-hidden="true"
        className="mt-0.5 size-4 shrink-0 text-tone-warning"
      />
      <span className="min-w-0 break-words">
        {t('deploy.notice', {
          size: sizeText(t, data.bytes, data.at_least),
          where: whereText(t, all),
        })}{' '}
        <Link
          to="/apps/$name/volumes"
          params={{ name: appName }}
          className="font-medium underline underline-offset-4"
        >
          {t('deploy.keep')}
        </Link>
      </span>
    </p>
  )
}

// ref: 5a4017939c6a
