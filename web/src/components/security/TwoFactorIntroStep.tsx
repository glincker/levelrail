import { useTranslation } from 'react-i18next'
import {
  KeyGlassIcon,
  ShieldCheckGlassIcon,
  SmartphoneGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { DialogDescription } from '@/components/ui/dialog'
import { ModalFooter, ModalHeader } from '@/components/ui/modal-shell'
import { BrandIcon } from '../BrandIcon'
import {
  AppTile,
  TwoFactorPhoneArt,
} from '@/brand-assets/two-factor/TwoFactorStory'

const POINTS = [
  { key: 'app', Icon: SmartphoneGlassIcon },
  { key: 'scan', Icon: ShieldCheckGlassIcon },
  { key: 'recovery', Icon: KeyGlassIcon },
] as const

const APPS = [
  { icon: 'google-authenticator', name: 'Google Authenticator' },
  { icon: 'onepassword', name: '1Password' },
  { icon: 'authy', name: 'Authy' },
  { icon: 'proton-authenticator', name: 'Proton Authenticator' },
] as const

/** Says what is about to happen before a secret is created or shown. */
export function TwoFactorIntroStep({
  cancelLabel,
  onCancel,
  onContinue,
}: {
  cancelLabel: string
  onCancel: () => void
  onContinue: () => void
}) {
  const { t } = useTranslation('twoFactorNudge')
  return (
    <>
      <ModalHeader>
        <DialogDescription>{t('intro.body')}</DialogDescription>
      </ModalHeader>
      <div className="grid items-center gap-x-6 gap-y-4 sm:grid-cols-2">
        <TwoFactorPhoneArt className="-mx-4 -mt-4 h-56 sm:mr-0 sm:-mb-4 sm:h-74 sm:mask-r-from-90%" />
        <div className="space-y-5">
          <ol className="space-y-4">
            {POINTS.map(({ key, Icon }) => (
              <li key={key} className="flex items-start gap-3">
                <Icon className="mt-0.5 size-6 shrink-0 text-brand" />
                <span>
                  <span className="block text-base font-semibold">
                    {t(`intro.${key}.title`)}
                  </span>
                  <span className="block text-sm text-muted-foreground">
                    {t(`intro.${key}.body`)}
                  </span>
                </span>
              </li>
            ))}
          </ol>
          <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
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
        </div>
      </div>
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onCancel}>
          {cancelLabel}
        </Button>
        <Button type="button" onClick={onContinue}>
          {t('intro.continue')}
        </Button>
      </ModalFooter>
    </>
  )
}
