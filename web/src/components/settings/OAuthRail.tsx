import { useTranslation } from 'react-i18next'
import {
  PageRail,
  PageRailRow,
  PageRailSection,
} from '@/components/shell/PageRail'
import { HelpLink } from '../HelpLink'
import type { OAuthProviderSettings } from '../../queries/oauth'
import { connectionState } from '../../lib/oauthProviders'

/** OAuthRail summarises sign-in providers (callback URLs live in each provider row) from the settings the page already loads. */
export function OAuthRail({ settings }: { settings: OAuthProviderSettings[] }) {
  const { t } = useTranslation('settings')
  const connected = settings.filter(
    (s) => connectionState(s) === 'connected',
  ).length

  return (
    <PageRail>
      <PageRailSection title={t('oauthPage.rail.summary')}>
        <PageRailRow label={t('oauthPage.rail.connected')}>
          {t('oauthPage.rail.connectedOf', {
            connected,
            total: settings.length,
          })}
        </PageRailRow>
      </PageRailSection>
      <PageRailSection title={t('oauthPage.rail.docs')}>
        <HelpLink
          path="/identity-and-access"
          label={t('oauthPage.rail.docsLink')}
          variant="inline"
        />
      </PageRailSection>
    </PageRail>
  )
}
