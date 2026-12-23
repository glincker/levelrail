import { useEffect } from 'react'
import { createFileRoute, useRouter } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { FlaskConicalGlassIcon, ServerGlassIcon } from '@thesvg/ui-react'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import {
  SettingsPage,
  SettingsPageIndex,
  SettingsSectionList,
} from '../../components/settingsKit/settingsPage'
import { SettingsSection } from '../../components/settingsKit/SettingsSection'
import { holdInView } from '../../components/settingsKit/holdInView'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { toast } from '@/components/ui/toast'
import { BetaFeatureCard } from '@/components/settings/BetaFeatureCard'
import { ServerProfileCard } from '@/components/settings/ServerProfileCard'
import {
  SettingsCardSkeleton,
  SettingsHeaderSkeleton,
} from '../../components/settings/SettingsSkeletons'
import { bannerFor, groupByMaturity } from '../../lib/betaFeatures'
import { safeReturnPath, type BetaFeaturesSearch } from '../../lib/experimental'
import {
  betaFeaturesQueryOptions,
  useBetaFeatures,
  useSetBetaFeature,
} from '../../queries/resourceAdvisor'

export const Route = createFileRoute('/settings/beta-features')({
  validateSearch: (search: Record<string, unknown>): BetaFeaturesSearch => ({
    feature: typeof search.feature === 'string' ? search.feature : undefined,
    from: typeof search.from === 'string' ? search.from : undefined,
  }),
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(betaFeaturesQueryOptions()),
  component: BetaFeaturesPage,
  pendingComponent: () => (
    <div className="space-y-6" aria-hidden="true">
      <SettingsHeaderSkeleton icon />
      <SettingsCardSkeleton rows={2} />
    </div>
  ),
})

// Longer operator notes (resourceAdvisor namespace) shown instead of the API summary.
type DetailKey =
  | 'settings.aiChatDescription'
  | 'settings.cliConsoleDescription'
  | 'settings.canvasDescription'
  | 'settings.mobileApiDescription'
  | 'settings.samlScimDescription'
  | 'settings.advisorDescription'

const DETAIL_KEYS: Partial<Record<string, DetailKey>> = {
  'ai-chat': 'settings.aiChatDescription',
  'cli-console': 'settings.cliConsoleDescription',
  canvas: 'settings.canvasDescription',
  'mobile-api': 'settings.mobileApiDescription',
  'saml-scim': 'settings.samlScimDescription',
  'resource-advisor': 'settings.advisorDescription',
}

function BetaFeaturesPage() {
  const { t } = useTranslation(['betaFeatures', 'settingsSections'])
  const { t: tAdvisor } = useTranslation('resourceAdvisor')
  const router = useRouter()
  const { feature: focus, from } = Route.useSearch()
  const { data: features = [] } = useBetaFeatures()
  const setFeature = useSetBetaFeature()
  const banner = bannerFor(features, focus)
  const back = safeReturnPath(from)

  useEffect(() => {
    if (!focus) return
    const el = document.getElementById(`feature-${focus}`)
    if (!el) return
    // Holds the row in view while sections above it finish laying out; plain scroll where observers are missing.
    if (typeof ResizeObserver === 'undefined' || !window.matchMedia) {
      el.scrollIntoView?.({ block: 'center' })
      return
    }
    return holdInView(el)
  }, [focus, features.length])

  function toggle(id: string, name: string, enabled: boolean) {
    setFeature.mutate(
      { feature: id, enabled },
      {
        onSuccess: (res) =>
          toast.add({
            type: 'success',
            title: t(res.enabled ? 'toggle.on' : 'toggle.off', { name }),
          }),
        onError: (err) =>
          toast.add({
            type: 'error',
            title: t('toggle.error', { name, message: err.message }),
          }),
      },
    )
  }

  const takeMeThere = back ? (
    <Button
      type="button"
      size="sm"
      onClick={() => {
        router.history.push(back)
      }}
    >
      {t('banner.takeMeThere')}
    </Button>
  ) : undefined

  return (
    <PageTemplate
      icon={<FlaskConicalGlassIcon size="1.4em" />}
      title={t('title')}
      description={t('description')}
      banners={
        <>
          {banner.kind === 'locked' && back ? (
            <Banner
              variant="warning"
              title={t('banner.title', { name: banner.feature.name })}
            >
              {banner.feature.pending_restart
                ? t('banner.bodyRestart')
                : t('banner.body')}
            </Banner>
          ) : null}
          {banner.kind === 'ready' && back ? (
            <Banner
              variant="success"
              title={t('banner.ready', { name: banner.feature.name })}
              action={takeMeThere}
            />
          ) : null}
          {banner.kind === 'unknown' ? (
            <Banner variant="info" title={t('banner.unknown')} />
          ) : null}
        </>
      }
    >
      <SettingsPage pageKey="settings-beta-features">
        <div className="space-y-3">
          <SettingsPageIndex
            label={t('betaFeaturesPage.sections.index', {
              ns: 'settingsSections',
            })}
          />
          <SettingsSectionList>
            <ServerProfileCard />
            {groupByMaturity(features).map((group) => (
              <SettingsSection
                key={group.maturity}
                id={`group-${group.maturity}`}
                icon={<ServerGlassIcon size="1.4em" aria-hidden="true" />}
                title={t(`groups.${group.maturity}`)}
                summary={t('betaFeaturesPage.sections.groupSummary', {
                  ns: 'settingsSections',
                  on: group.items.filter((f) => f.enabled).length,
                  total: group.items.length,
                })}
                modified={group.items.some((f) => f.id === focus)}
                keywords={group.items.map((f) => f.name).join(' ')}
              >
                {group.items.map((f) => {
                  const detailKey = DETAIL_KEYS[f.id]
                  return (
                    <BetaFeatureCard
                      key={f.id}
                      feature={f}
                      highlighted={f.id === focus}
                      pending={setFeature.isPending}
                      onToggle={(enabled) => {
                        toggle(f.id, f.name, enabled)
                      }}
                      detail={detailKey ? tAdvisor(detailKey) : undefined}
                    />
                  )
                })}
              </SettingsSection>
            ))}
          </SettingsSectionList>
        </div>
      </SettingsPage>
    </PageTemplate>
  )
}
