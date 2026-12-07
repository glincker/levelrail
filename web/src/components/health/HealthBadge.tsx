import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { TONE_BADGE_VARIANT } from '../kit/tone'
import { useHealthVerdict } from './useHealthVerdict'
import { VERDICT_TONE } from './verdictStyle'

/** The app header status: the same verdict the Health page shows. */
export function HealthBadge({
  name,
  detailed,
}: Readonly<{ name: string; detailed: boolean }>) {
  const { t } = useTranslation('settingsKit')
  const { verdict } = useHealthVerdict(name, detailed)
  return (
    <Badge variant={TONE_BADGE_VARIANT[VERDICT_TONE[verdict.state]]}>
      {t(`healthPage.state.${verdict.label}`)}
    </Badge>
  )
}

// ref: d12deafb1b27
