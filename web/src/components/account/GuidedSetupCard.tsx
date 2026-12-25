import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { SparklesGlassIcon } from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import { onboardingActive, useMeOnboarding } from '../../queries/meOnboarding'
import { SettingsSection } from '../settingsKit/SettingsSection'

/** GuidedSetupCard opens guided setup again whenever the server has it switched on. */
export function GuidedSetupCard() {
  const { t } = useTranslation('onboarding')
  const { data } = useMeOnboarding()
  if (!onboardingActive(data)) return null
  return (
    <SettingsSection
      id="guided-setup"
      icon={<SparklesGlassIcon size="1.4em" />}
      title={t('settings.title')}
      description={t('settings.body')}
      actions={
        <Link
          to="/welcome"
          className={buttonVariants({ size: 'sm', variant: 'outline' })}
        >
          {t('settings.open')}
        </Link>
      }
    />
  )
}

// ref: 5df8d0b96f95
