import { useState } from 'react'
import { useSuspenseQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CopyGlassIcon,
  ExternalLinkGlassIcon,
  PlusGlassIcon,
} from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { copyText } from '@/lib/clipboard'
import {
  PROVIDER_CONSOLES,
  brandKeyFor,
  callbackUrl,
  connectionState,
} from '../../lib/oauthProviders'
import { oauthSettingsQueryOptions } from '../../queries/oauth'
import { BrandTile } from '../BrandLogoBadge'
import { OAuthProviderForm } from '../OAuthProviderForm'
import { LogoTiles } from './LogoTiles'
import { ConnectedRow, MiniWizard } from './MiniWizard'

const STAGES = ['provider', 'register', 'keys', 'done'] as const
type Stage = (typeof STAGES)[number]

const SUGGESTED = 'github'

/** SigninStep connects one identity provider: pick it, register this server there, paste the keys. */
export default function SigninStep() {
  const { t } = useTranslation(['settings', 'onboarding'])
  const { data } = useSuspenseQuery(oauthSettingsQueryOptions())
  const connected = data.filter((s) => connectionState(s) === 'connected')
  const [stage, setStage] = useState<Stage>(
    connected.length > 0 ? 'done' : 'provider',
  )
  const [picked, setPicked] = useState('')
  const settings = data.find((s) => s.provider === picked)
  const nameOf = (provider: string) =>
    t(`oauthPage.providers.${provider}`, { defaultValue: provider })
  const markOf = (provider: string) => (
    <BrandTile name={brandKeyFor(provider)} label={nameOf(provider)} />
  )
  const name = nameOf(picked)
  const callback = callbackUrl(window.location.origin, picked)
  const consoleUrl = PROVIDER_CONSOLES[picked]
  const open = (provider: string) => {
    setPicked(provider)
    setStage('register')
  }

  return (
    <MiniWizard
      title={t(`onboarding:signin.${stage}`, { provider: name })}
      hint={
        stage === 'register'
          ? t('onboarding:signin.registerHint', { provider: name })
          : undefined
      }
      index={STAGES.indexOf(stage)}
      count={STAGES.length}
      onBack={
        stage === 'register'
          ? () => setStage('provider')
          : stage === 'keys'
            ? () => setStage('register')
            : undefined
      }
    >
      {stage === 'provider' ? (
        <LogoTiles
          label={t('onboarding:signin.provider')}
          onPick={open}
          tiles={data.map((s) => ({
            id: s.provider,
            name: nameOf(s.provider),
            mark: markOf(s.provider),
            suggested: s.provider === SUGGESTED,
            connected: connectionState(s) === 'connected',
          }))}
        />
      ) : null}
      {stage === 'register' ? (
        <div className="space-y-4">
          <div className="flex items-center gap-2">
            <Input
              readOnly
              value={callback}
              className="min-w-0 flex-1 font-mono"
              aria-label={t('oauthPage.callbackLabel')}
              onFocus={(e) => e.currentTarget.select()}
            />
            <Button
              type="button"
              variant="outline"
              onClick={() =>
                void copyText(callback, undefined, {
                  title: t('oauthPage.callbackCopied'),
                })
              }
            >
              <CopyGlassIcon aria-hidden="true" />
              {t('oauthPage.copyCallback')}
            </Button>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {consoleUrl ? (
              <a
                href={consoleUrl}
                target="_blank"
                rel="noreferrer"
                className={buttonVariants({ variant: 'outline' })}
              >
                {t('onboarding:signin.console', { provider: name })}
                <ExternalLinkGlassIcon aria-hidden="true" />
              </a>
            ) : null}
            <Button type="button" onClick={() => setStage('keys')}>
              {t('onboarding:signin.registered')}
            </Button>
          </div>
        </div>
      ) : null}
      {stage === 'keys' && settings ? (
        <OAuthProviderForm
          key={settings.provider}
          settings={settings}
          label={name}
          guided={{
            submitLabel: t('onboarding:signin.turnOn'),
            onSaved: () => setStage('done'),
          }}
        />
      ) : null}
      {stage === 'done' ? (
        <div className="space-y-4">
          <ul className="grid gap-2 sm:grid-cols-2">
            {connected.map((s) => (
              <li key={s.provider}>
                <ConnectedRow
                  mark={markOf(s.provider)}
                  name={nameOf(s.provider)}
                  detail={t('oauthPage.state.connected')}
                  tone="success"
                >
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    aria-label={`${t('oauthPage.configure')} ${nameOf(s.provider)}`}
                    onClick={() => open(s.provider)}
                  >
                    {t('oauthPage.configure')}
                  </Button>
                </ConnectedRow>
              </li>
            ))}
          </ul>
          <Button
            type="button"
            variant="outline"
            onClick={() => setStage('provider')}
          >
            <PlusGlassIcon aria-hidden="true" />
            {t('onboarding:wizard.another')}
          </Button>
        </div>
      ) : null}
    </MiniWizard>
  )
}

// ref: f239b1cc235a
