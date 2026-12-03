import type { ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { SettingsGlassIcon } from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Banner } from '@/components/ui/banner'
import { Badge } from '@/components/ui/badge'
import { GeneralRail } from './SettingsRails'
import { DockerProblem } from './DockerProblem'
import { useDockerDegradedPoll } from '../../queries/dockerIntegration'
import { systemStatusKeys, useSystemStatus } from '../../queries/systemStatus'

export function GeneralPageShell({ children }: { children: ReactNode }) {
  const { t } = useTranslation('settings')
  const { data: status } = useSystemStatus()
  const queryClient = useQueryClient()
  const dockerHealth = useDockerDegradedPoll()
  const healthy = status.docker_connected && status.secrets_configured

  return (
    <PageTemplate
      icon={<SettingsGlassIcon size="1.4em" />}
      eyebrow={t('generalPage.eyebrow')}
      title={t('generalPage.title')}
      description={t('generalPage.description')}
      aside={<GeneralRail />}
      asideLabel={t('generalPage.rail.label')}
      helpPath="/troubleshooting"
      helpLabel={t('generalPage.help')}
      status={
        <Badge variant={healthy ? 'success' : 'warning'}>
          {healthy
            ? t('generalPage.status.healthy')
            : t('generalPage.status.attention')}
        </Badge>
      }
      banners={
        !status.docker_connected ? (
          <DockerProblem
            error={status.docker_error}
            checking={dockerHealth.isFetching}
            onRecheck={() => {
              void dockerHealth.refetch()
              void queryClient.invalidateQueries({
                queryKey: systemStatusKeys.all,
              })
            }}
          />
        ) : !status.secrets_configured ? (
          <Banner variant="warning" title={t('generalPage.banner.secrets')}>
            {t('generalPage.banner.secretsBody')}
          </Banner>
        ) : null
      }
    >
      {children}
    </PageTemplate>
  )
}
