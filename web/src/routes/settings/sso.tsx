import { createFileRoute } from '@tanstack/react-router'
import { useSuspenseQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  FileTextGlassIcon,
  IdCardGlassIcon,
  InboxGlassIcon,
  KeyGlassIcon,
  RefreshCwGlassIcon,
  ShieldAlertGlassIcon,
  UniversityGlassIcon,
} from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Banner } from '@/components/ui/banner'
import { Badge } from '@/components/ui/badge'
import {
  SettingsPage,
  SettingsPageIndex,
  SettingsSectionList,
} from '../../components/settingsKit/settingsPage'
import { SettingsSection } from '../../components/settingsKit/SettingsSection'
import { CopyField } from '@/components/traffic/CopyField'
import {
  SettingsCardSkeleton,
  SettingsHeaderSkeleton,
} from '@/components/settings/SettingsSkeletons'
import { SAMLConnectionList } from '@/components/settings/sso/SAMLConnectionList'
import { SSOEnforcementCard } from '@/components/settings/sso/SSOEnforcementCard'
import { SSOGroupMappingsCard } from '@/components/settings/sso/SSOGroupMappingsCard'
import { OIDCPolicyList } from '@/components/settings/sso/OIDCPolicyList'
import { SCIMCard } from '@/components/settings/sso/SCIMCard'
import {
  samlConnectionsQueryOptions,
  scimTokensQueryOptions,
  ssoMappingsQueryOptions,
  ssoSettingsQueryOptions,
} from '../../queries/sso'
import { oauthSSOPoliciesQueryOptions } from '../../queries/ssoOidc'
import { roleListQueryOptions } from '../../queries/roles'
import { requireExperimental } from '../../lib/experimental'

// Root only server-side: every /api/v1/sso route requires AbilityRoot.
export const Route = createFileRoute('/settings/sso')({
  beforeLoad: ({ context: { queryClient }, location }) =>
    requireExperimental(queryClient, 'saml-scim', location.href),
  loader: ({ context: { queryClient } }) =>
    Promise.all([
      queryClient.ensureQueryData(samlConnectionsQueryOptions()),
      queryClient.ensureQueryData(oauthSSOPoliciesQueryOptions()),
      queryClient.ensureQueryData(ssoMappingsQueryOptions()),
      queryClient.ensureQueryData(ssoSettingsQueryOptions()),
      queryClient.ensureQueryData(roleListQueryOptions()),
      queryClient.ensureQueryData(scimTokensQueryOptions()),
    ]),
  component: SSOSettingsPage,
  pendingComponent: SSOSettingsSkeleton,
})

function SSOSettingsSkeleton() {
  return (
    <div className="space-y-6" aria-hidden="true">
      <SettingsHeaderSkeleton icon />
      <SettingsCardSkeleton description={false} rows={3} />
      <SettingsCardSkeleton description={false} rows={2} />
    </div>
  )
}

function SSOSettingsPage() {
  const { t } = useTranslation(['sso', 'settingsSections'])
  const { data: connections } = useSuspenseQuery(samlConnectionsQueryOptions())
  const { data: oidcPolicies } = useSuspenseQuery(
    oauthSSOPoliciesQueryOptions(),
  )
  const { data: mappings } = useSuspenseQuery(ssoMappingsQueryOptions())
  const { data: settings } = useSuspenseQuery(ssoSettingsQueryOptions())
  const { data: roles } = useSuspenseQuery(roleListQueryOptions())
  const { data: scimTokens } = useSuspenseQuery(scimTokensQueryOptions())
  const on = connections.filter((c) => c.enabled && c.configured).length
  const blocked =
    settings.master_key_missing || Boolean(settings.base_url_error)

  return (
    <PageTemplate
      icon={<IdCardGlassIcon size="1.4em" />}
      eyebrow={t('page.eyebrow')}
      title={t('page.title')}
      description={t('page.description')}
      helpPath="/sso-oidc"
      status={
        <Badge variant={on > 0 ? 'success' : 'muted'}>
          {t('page.connectedCount', { count: on })}
        </Badge>
      }
      banners={
        blocked ? (
          <Banner variant="warning" title={t('page.setupBanner.title')}>
            {settings.master_key_missing
              ? t('page.setupBanner.masterKey')
              : t('page.setupBanner.baseUrl')}
          </Banner>
        ) : undefined
      }
    >
      <SettingsPage pageKey="settings-sso">
        <div className="space-y-3">
          <SettingsPageIndex
            label={t('ssoPage.sections.index', { ns: 'settingsSections' })}
          />
          <SettingsSectionList>
            <SettingsSection
              id="saml"
              icon={<UniversityGlassIcon size="1.4em" aria-hidden="true" />}
              title={t('list.title')}
              description={t('list.description')}
              summary={t('ssoPage.sections.samlSummary', {
                ns: 'settingsSections',
                on,
                total: connections.length,
              })}
              modified={on > 0}
              keywords={t('ssoPage.sections.samlKeywords', {
                ns: 'settingsSections',
              })}
            >
              <SAMLConnectionList
                connections={connections}
                roles={roles}
                embedded
              />
            </SettingsSection>
            <SettingsSection
              id="oidc"
              icon={<KeyGlassIcon size="1.4em" aria-hidden="true" />}
              title={t('oidc.title')}
              description={t('oidc.description')}
              summary={t('ssoPage.sections.oidcSummary', {
                ns: 'settingsSections',
                count: oidcPolicies.length,
              })}
              keywords={t('ssoPage.sections.oidcKeywords', {
                ns: 'settingsSections',
              })}
            >
              <OIDCPolicyList policies={oidcPolicies} roles={roles} embedded />
            </SettingsSection>
            <SettingsSection
              id="group-mappings"
              icon={<InboxGlassIcon size="1.4em" aria-hidden="true" />}
              title={t('mappings.title')}
              description={t('mappings.description')}
              summary={t('ssoPage.sections.mappingsSummary', {
                ns: 'settingsSections',
                count: mappings.mappings.length,
              })}
              keywords={t('ssoPage.sections.mappingsKeywords', {
                ns: 'settingsSections',
              })}
            >
              <SSOGroupMappingsCard
                key={mappings.mappings.map((m) => m.group).join('|')}
                mappings={mappings.mappings}
                roles={roles}
                embedded
              />
            </SettingsSection>
            <SettingsSection
              id="enforcement"
              icon={<ShieldAlertGlassIcon size="1.4em" aria-hidden="true" />}
              title={t('enforce.title')}
              description={t('enforce.description')}
              summary={t(
                settings.enforce_sso
                  ? 'ssoPage.sections.enforceOn'
                  : 'ssoPage.sections.enforceOff',
                { ns: 'settingsSections' },
              )}
              modified={settings.enforce_sso}
              keywords={t('ssoPage.sections.enforceKeywords', {
                ns: 'settingsSections',
              })}
            >
              <SSOEnforcementCard settings={settings} embedded />
            </SettingsSection>
            <SettingsSection
              id="scim"
              icon={<RefreshCwGlassIcon size="1.4em" aria-hidden="true" />}
              title={t('scim.title')}
              description={t('scim.description')}
              summary={t('ssoPage.sections.scimSummary', {
                ns: 'settingsSections',
                count: scimTokens.length,
              })}
              keywords={t('ssoPage.sections.scimKeywords', {
                ns: 'settingsSections',
              })}
            >
              <SCIMCard
                settings={settings}
                tokens={scimTokens}
                roles={roles}
                embedded
              />
            </SettingsSection>
            <SettingsSection
              id="sp-certificate"
              icon={<FileTextGlassIcon size="1.4em" aria-hidden="true" />}
              title={t('spCert.title')}
              description={t('spCert.description')}
              summary={t(
                settings.sp_certificate
                  ? 'ssoPage.sections.certReady'
                  : 'ssoPage.sections.certNone',
                { ns: 'settingsSections' },
              )}
              keywords={t('ssoPage.sections.certKeywords', {
                ns: 'settingsSections',
              })}
            >
              <div className="p-4">
                {settings.sp_certificate ? (
                  <CopyField
                    value={settings.sp_certificate}
                    label={t('spCert.title')}
                    multiline
                  />
                ) : (
                  <p className="text-sm text-muted-foreground">
                    {t('spCert.none')}
                  </p>
                )}
              </div>
            </SettingsSection>
          </SettingsSectionList>
        </div>
      </SettingsPage>
    </PageTemplate>
  )
}
