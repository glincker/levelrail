import { useState } from 'react'
import { useSuspenseQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { brandKeyFor, connectionState } from '../../lib/oauthProviders'
import { oauthSettingsQueryOptions } from '../../queries/oauth'
import { BrandTile } from '../BrandLogoBadge'
import { OAuthProviderForm } from '../OAuthProviderForm'
import { ChoiceGroup } from '../settings/ChoiceGroup'

/** SigninStep is a logo grid with the form of the one picked provider below it. */
export default function SigninStep() {
  const { t } = useTranslation(['settings', 'onboarding'])
  const { data } = useSuspenseQuery(oauthSettingsQueryOptions())
  const [picked, setPicked] = useState('')
  const settings =
    data.find((s) => s.provider === picked) ??
    data.find((s) => connectionState(s) !== 'unconfigured') ??
    data[0]
  if (!settings) return null
  const labelFor = (provider: string) =>
    t(`oauthPage.providers.${provider}`, { defaultValue: provider })

  return (
    <div className="space-y-4">
      <ChoiceGroup
        compact
        label={t('onboarding:steps.signin.title')}
        value={settings.provider}
        defaultLabel=""
        recommendedLabel=""
        onChange={setPicked}
        options={data.map((s) => {
          const state = connectionState(s)
          return {
            value: s.provider,
            block: true,
            label: labelFor(s.provider),
            hint:
              state === 'unconfigured'
                ? undefined
                : t(`oauthPage.state.${state}`),
            sample: (
              <BrandTile
                name={brandKeyFor(s.provider)}
                label={labelFor(s.provider)}
                size="sm"
              />
            ),
          }
        })}
      />
      <OAuthProviderForm
        key={settings.provider}
        settings={settings}
        label={labelFor(settings.provider)}
      />
    </div>
  )
}

// ref: f239b1cc235a
