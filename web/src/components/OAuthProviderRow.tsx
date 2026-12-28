import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CopyGlassIcon,
  ExternalLinkGlassIcon,
  SettingsGlassIcon,
} from '@thesvg/ui-react'
import type { OAuthProviderSettings } from '../queries/oauth'
import {
  PROVIDER_CONSOLES,
  brandKeyFor,
  callbackUrl,
  connectionState,
} from '../lib/oauthProviders'
import { BrandTile } from './BrandLogoBadge'
import { OAuthProviderForm } from './OAuthProviderForm'
import { Badge } from './ui/badge'
import { SettingsSection } from './settingsKit/SettingsSection'
import { SettingRow } from './settingsKit/SettingRow'
import { Button, buttonVariants } from './ui/button'
import { ModalShell } from './ui/modal-shell'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useServerBase } from '../lib/serverAddress'

const STATE_BADGE = {
  connected: 'success',
  disabled: 'muted',
  unconfigured: 'outline',
} as const

/** OAuthProviderRow is one provider section; its button opens the setup form in a modal. */
export function OAuthProviderRow({
  settings,
}: {
  settings: OAuthProviderSettings
}) {
  const { t } = useTranslation(['settings', 'settingsSections'])
  const [open, setOpen] = useState(false)
  const state = connectionState(settings)
  const { base } = useServerBase()
  const callback = callbackUrl(base, settings.provider)
  const label = t(`oauthPage.providers.${settings.provider}`, {
    defaultValue: settings.provider,
  })

  const copyCallback = () => {
    void copyText(callback, undefined, { title: t('oauthPage.callbackCopied') })
  }
  const next = t(`oauthPage.next.${state}`, { provider: label })
  const action = t(
    state === 'unconfigured' ? 'oauthPage.setUp' : 'oauthPage.configure',
  )
  const consoleUrl = PROVIDER_CONSOLES[settings.provider]
  const consoleLink = consoleUrl ? (
    <a
      href={consoleUrl}
      target="_blank"
      rel="noreferrer"
      className={buttonVariants({ variant: 'link', size: 'sm' })}
    >
      {t('oauthPage.openConsole', { provider: label })}
      <ExternalLinkGlassIcon aria-hidden="true" />
    </a>
  ) : null

  return (
    <SettingsSection
      id={`provider-${settings.provider}`}
      icon={
        <BrandTile
          name={brandKeyFor(settings.provider)}
          label={label}
          size="sm"
        />
      }
      title={label}
      description={next}
      summary={`${t(`oauthPage.state.${state}`)}. ${next}`}
      modified={state !== 'unconfigured'}
      keywords={t('oauthPage.sections.providerKeywords', {
        ns: 'settingsSections',
        provider: label,
      })}
      status={
        <Badge variant={STATE_BADGE[state]}>
          {t(`oauthPage.state.${state}`)}
        </Badge>
      }
      persistentActions
      actions={
        <>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={t('oauthPage.copyCallbackFor', { provider: label })}
            title={t('oauthPage.copyCallbackFor', { provider: label })}
            onClick={copyCallback}
          >
            <CopyGlassIcon size="1.4em" aria-hidden="true" />
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            aria-label={`${action} ${label}`}
            onClick={() => setOpen(true)}
          >
            <SettingsGlassIcon size="1.4em" aria-hidden="true" />
            {action}
          </Button>
        </>
      }
    >
      <SettingRow
        label={t('oauthPage.rail.callbacks')}
        control={
          <div className="flex min-w-0 flex-wrap items-center justify-end gap-2">
            <TruncatedText
              as="code"
              text={callback}
              className="min-w-0 truncate font-mono text-xs text-muted-foreground"
            />
            {consoleLink}
          </div>
        }
      />
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="md"
        keepOpenOnOutsidePress
        focusBody
        logo={
          <BrandTile
            name={brandKeyFor(settings.provider)}
            label={label}
            size="sm"
          />
        }
        title={t('oauthPage.sheet.title', { provider: label })}
        subtitle={t('oauthPage.sheet.description')}
      >
        <div className="space-y-3">
          {consoleLink}
          <OAuthProviderForm
            settings={settings}
            label={label}
            onDone={() => setOpen(false)}
          />
        </div>
      </ModalShell>
    </SettingsSection>
  )
}
