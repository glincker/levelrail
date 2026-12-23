import { useTranslation } from 'react-i18next'
import { GitBranchGlassIcon } from '@thesvg/ui-react'
import { Skeleton } from '@/components/ui/skeleton'
import { PageBanner } from '../PageBanner'
import { GitConnectionsDiagram } from '../banners/GitConnectionsDiagram'
import { BrandIcon } from '../BrandIcon'
import { SettingsSection } from '../settingsKit/SettingsSection'
import {
  SettingsPage,
  SettingsPageIndex,
  SettingsSectionList,
} from '../settingsKit/settingsPage'
import { AddAccountMenu } from './AddAccountMenu'
import { GitProviderStrip } from './GitProviderStrip'
import { GitAccountRow } from './GitAccountRow'
import { useGitAccounts } from '../../queries/gitAccounts'
import {
  bannerSize,
  countNeedingAttention,
  groupByHost,
} from '../../lib/gitAccounts'

const BRAND = {
  github: 'github',
  gitlab: 'gitlab',
  bitbucket: 'bitbucket',
  bitbucket_server: 'bitbucket',
  gitea: 'gitea',
  forgejo: 'forgejo',
  azure_devops: 'azure',
} as const

export function GitConnectionsPage() {
  const { t } = useTranslation(['settings', 'settingsSections'])
  const { accounts, isLoading, isError } = useGitAccounts()
  const size = bannerSize(accounts)
  const attention = countNeedingAttention(accounts)
  const hero = size === 'hero'

  let body: React.ReactNode
  if (isLoading) {
    body = <Skeleton className="h-40 w-full" />
  } else if (isError) {
    body = (
      <p className="text-sm text-destructive">
        {t('gitConnectionsHub.loadFailed')}
      </p>
    )
  } else if (hero) {
    body = (
      <p className="max-w-prose text-sm text-muted-foreground">
        {t('gitConnectionsHub.banner.whatFor')}
      </p>
    )
  } else {
    body = (
      <div className="space-y-3">
        {attention > 0 ? (
          <p className="text-sm text-muted-foreground" role="status">
            {t('gitConnectionsHub.attention', { count: attention })}
          </p>
        ) : null}
        <SettingsPageIndex
          label={t('gitPage.sections.pageIndex', { ns: 'settingsSections' })}
        />
        <SettingsSectionList>
          {groupByHost(accounts).map((group) => {
            const needs = countNeedingAttention(group.accounts)
            const host = t(`gitConnectionsHub.hosts.${group.provider}.name`)
            return (
              <SettingsSection
                key={group.provider}
                id={`git-host-${group.provider}`}
                icon={
                  <BrandIcon name={BRAND[group.provider]} className="size-5" />
                }
                title={host}
                description={t('gitPage.sections.description', {
                  ns: 'settingsSections',
                  host,
                })}
                summary={t('gitPage.sections.summary', {
                  ns: 'settingsSections',
                  count: group.accounts.length,
                })}
                keywords={`${group.provider} git account connect repository oauth token`}
                attention={
                  needs > 0
                    ? {
                        label: t('gitPage.sections.attention', {
                          ns: 'settingsSections',
                          count: needs,
                        }),
                      }
                    : undefined
                }
                modified={group.accounts.length > 0}
              >
                <ul className="divide-y divide-border px-4">
                  {group.accounts.map((account) => (
                    <GitAccountRow key={account.key} account={account} />
                  ))}
                </ul>
              </SettingsSection>
            )
          })}
        </SettingsSectionList>
      </div>
    )
  }

  return (
    <div className="mx-auto flex w-full min-w-0 max-w-(--glinr-content-max) flex-col gap-(--glinr-page-gap)">
      <PageBanner
        icon={<GitBranchGlassIcon size="1.4em" />}
        titleKey="settings:gitConnectionsHub.title"
        descriptionKey={
          hero
            ? 'settings:gitConnectionsHub.banner.description'
            : 'settings:gitConnectionsHub.description'
        }
        action={<AddAccountMenu />}
        illustration={<GitConnectionsDiagram size={size} />}
        size={size}
      />
      <GitProviderStrip
        accounts={accounts}
        stateKnown={!isLoading && !isError}
      />
      <SettingsPage pageKey="settings-git-connections">{body}</SettingsPage>
    </div>
  )
}
