import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { aiControlQueryOptions, useAiControl } from '../../queries/aiControl'
import { AiControlCard } from '../../components/AiControlCard'
import { AgentPermissionsSection } from '../../components/settings/AgentPermissionsSection'
import {
  SettingsCardSkeleton,
  SettingsHeaderSkeleton,
} from '../../components/settings/SettingsSkeletons'
import {
  SettingsPage,
  SettingsPageIndex,
  SettingsSectionList,
} from '../../components/settingsKit/settingsPage'
import { SettingsSection } from '../../components/settingsKit/SettingsSection'
import { PageTemplate } from '@/components/shell/PageTemplate'

export const Route = createFileRoute('/settings/ai-control')({
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(aiControlQueryOptions()),
  component: AiControlPage,
  pendingComponent: AiControlSkeleton,
})

function AiControlSkeleton() {
  return (
    <div className="space-y-6" aria-hidden="true">
      <SettingsHeaderSkeleton icon />
      <SettingsCardSkeleton rows={4} />
    </div>
  )
}

function AiControlPage() {
  const { t } = useTranslation(['settings', 'settingsSections'])
  const { data: settings } = useAiControl()

  return (
    <PageTemplate
      icon={<ShieldCheckGlassIcon className="text-tone-success" size="1.4em" />}
      title={t('aiControl.title')}
      description={t('aiControl.description')}
    >
      <SettingsPage pageKey="settings-ai-control">
        <div className="space-y-3">
          <SettingsPageIndex
            label={t('aiControlPage.sections.index', {
              ns: 'settingsSections',
            })}
          />
          <SettingsSectionList>
            <SettingsSection
              id="mode"
              icon={<ShieldCheckGlassIcon size="1.4em" aria-hidden="true" />}
              title={t('aiControlPage.sections.mode.title', {
                ns: 'settingsSections',
              })}
              description={t('aiControlPage.sections.mode.description', {
                ns: 'settingsSections',
              })}
              summary={t(`aiControl.modes.${settings.mode}.label`)}
              modified={settings.mode !== 'off'}
              keywords="ai agent mode off observe operate environment kinds revoke tokens"
            >
              <AiControlCard
                key={settings.updated_at}
                settings={settings}
                embedded
              />
            </SettingsSection>
            <AgentPermissionsSection />
          </SettingsSectionList>
        </div>
      </SettingsPage>
    </PageTemplate>
  )
}
