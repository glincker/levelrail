import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  AppTile,
  TwoFactorPhoneArt,
} from '@/brand-assets/two-factor/TwoFactorStory'
import { twoFactorStatusQueryOptions } from '../../queries/twoFactor'
import { BrandIcon } from '../BrandIcon'
import { TwoFactorRow } from '../security/TwoFactorCard'

const APPS = [
  { icon: 'google-authenticator', name: 'Google Authenticator' },
  { icon: 'onepassword', name: '1Password' },
  { icon: 'authy', name: 'Authy' },
  { icon: 'proton-authenticator', name: 'Proton Authenticator' },
] as const

/** TwoFactorStep runs the same setup as the account page; its dialog explains each part as it comes. */
export default function TwoFactorStep() {
  const { t } = useTranslation('twoFactorNudge')
  const on =
    useQuery({ ...twoFactorStatusQueryOptions(), retry: false }).data
      ?.enabled ?? false
  return (
    <div className="space-y-5">
      <TwoFactorRow id="onboarding-two-factor" />
      {on ? null : (
        <div className="flex flex-wrap items-center gap-3">
          <span className="text-sm text-muted-foreground">
            {t('intro.worksWith')}
          </span>
          <span className="flex gap-2">
            {APPS.map(({ icon, name }) => (
              <AppTile key={icon} label={name}>
                <BrandIcon name={icon} onLight className="size-full" />
              </AppTile>
            ))}
          </span>
        </div>
      )}
      <TwoFactorPhoneArt className="hidden h-64 overflow-hidden rounded-2xl sm:block" />
    </div>
  )
}

// ref: 42f77d3dd151
