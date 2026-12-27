import { useTranslation } from 'react-i18next'
import { ApiError } from '../../lib/apiError'

const QUOTA_CODE = 'quota_exceeded'

// Explains a quota refusal and points at the page that shows the limit.
// The link opens a new tab so a half filled create form is not lost.
export function QuotaReachedHint({ error }: { error: unknown }) {
  const { t } = useTranslation('quotaHeadroom')
  if (!(error instanceof ApiError) || error.code !== QUOTA_CODE) return null
  // The server message starts with the scope that refused the change.
  const team = error.message.startsWith('team ')
  return (
    <p className="text-sm" data-testid="quota-reached-hint">
      {t('reached.explain')}{' '}
      <a
        href={team ? '/settings/teams' : '/projects'}
        target="_blank"
        rel="noreferrer"
        className="font-medium underline"
      >
        {team ? t('reached.teamLink') : t('reached.projectLink')}
      </a>
    </p>
  )
}

// ref: e4bd7976135c
