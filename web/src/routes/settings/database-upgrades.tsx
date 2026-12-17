import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { DatabaseGlassIcon } from '@thesvg/ui-react'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { PageHeader } from '../../components/shell/PageHeader'
import {
  SettingsPage,
  SettingsSectionList,
} from '../../components/settingsKit/settingsPage'
import { SettingsSection } from '../../components/settingsKit/SettingsSection'
import { PolicyForm } from '../../components/databaseUpgrades/PolicyForm'
import {
  usePlatformUpgradePolicy,
  useSetPlatformUpgradePolicy,
} from '../../queries/databaseUpgrades'

export const Route = createFileRoute('/settings/database-upgrades')({
  component: DatabaseUpgradesSettingsPage,
})

function DatabaseUpgradesSettingsPage() {
  const { t } = useTranslation('settings')
  const { t: ts } = useTranslation('settingsSections')
  const { t: tUpgrades } = useTranslation('databaseUpgrades')
  const { data, isLoading, error } = usePlatformUpgradePolicy()
  const save = useSetPlatformUpgradePolicy()

  return (
    <div className="space-y-6">
      <PageHeader
        title={t('databaseUpgrades.title')}
        description={t('databaseUpgrades.description')}
      />
      <SettingsPage pageKey="settings-database-upgrades">
        <SettingsSectionList>
          <SettingsSection
            id="upgrade-policy"
            icon={<DatabaseGlassIcon size="1.4em" aria-hidden="true" />}
            title={t('databaseUpgrades.formTitle')}
            description={t('databaseUpgrades.formDescription')}
            keywords={ts('databaseUpgradesPage.sections.policy.keywords')}
            modified={data ? !data.inherited : false}
          >
            <div className="p-4">
              {isLoading ? (
                <Skeleton className="h-48 w-full" />
              ) : error || !data ? (
                <Alert variant="destructive">
                  <AlertDescription>
                    {t('databaseUpgrades.loadFailed', {
                      error: error?.message ?? '',
                    })}
                  </AlertDescription>
                </Alert>
              ) : (
                <PolicyForm
                  key={JSON.stringify(data)}
                  idPrefix="platform-upgrade-policy"
                  policy={data}
                  editable
                  saving={save.isPending}
                  onSave={(input) => {
                    save.mutate(input, {
                      onSuccess: () => {
                        toast.add({
                          title: tUpgrades('policy.saved'),
                          type: 'success',
                        })
                      },
                      onError: (err) => {
                        toast.add({
                          title: tUpgrades('policy.failedToast'),
                          description: err.message,
                          type: 'error',
                        })
                      },
                    })
                  }}
                />
              )}
            </div>
          </SettingsSection>
        </SettingsSectionList>
      </SettingsPage>
    </div>
  )
}
