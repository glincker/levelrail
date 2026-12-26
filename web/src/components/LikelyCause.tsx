import { useTranslation } from 'react-i18next'
import { InfoTip, StatusPill } from '@/components/kit'

export function LikelyCause() {
  const { t } = useTranslation('observability')
  return (
    <span className="inline-flex items-center gap-0.5">
      <StatusPill
        tone="warning"
        size="sm"
        label={t('investigation.likelyCause')}
      />
      <InfoTip label={t('investigation.aboutLikelyCause')}>
        {t('investigation.likelyCauseHelp')}
      </InfoTip>
    </span>
  )
}

// ref: d57af5b05029
