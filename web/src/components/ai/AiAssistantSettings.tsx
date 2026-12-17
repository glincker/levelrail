import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  BotGlassIcon,
  LayersGlassIcon,
  LockGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  useAiConfig,
  type AiSelection,
} from '../../queries/aiAssistantSettings'
import { useAiProviders, useUpdateAiRouting } from '../../queries/aiProviders'
import { SettingsSection } from '../settingsKit/SettingsSection'
import { AiFallbackList } from './AiFallbackList'
import { AiProviderDrawer } from './AiProviderDrawer'
import { AiProviderGrid } from './AiProviderGrid'
import { AiUsagePanel } from './AiUsagePanel'

export function AiAssistantSettings() {
  const { t } = useTranslation(['settings', 'settingsSections'])
  const isRoot = useIsRoot()
  const providersQuery = useAiProviders()
  const configQuery = useAiConfig()
  const routing = useUpdateAiRouting()
  const [openId, setOpenId] = useState<string | null>(null)

  const providersTitle = t('aiAssistantPage.sections.providers.title', {
    ns: 'settingsSections',
  })
  const providersDescription = t(
    'aiAssistantPage.sections.providers.description',
    { ns: 'settingsSections' },
  )

  if (providersQuery.isPending) {
    return (
      <SettingsSection
        id="providers"
        icon={<BotGlassIcon size="1.4em" />}
        title={providersTitle}
        description={providersDescription}
      >
        <div
          className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3"
          aria-hidden="true"
        >
          {Array.from({ length: 6 }, (_, i) => (
            <Skeleton key={i} className="h-28 w-full rounded-xl" />
          ))}
        </div>
      </SettingsSection>
    )
  }

  if (providersQuery.isError) {
    return (
      <SettingsSection
        id="providers"
        icon={<BotGlassIcon size="1.4em" />}
        title={providersTitle}
        description={providersDescription}
        attention={{ label: t('aiAssistantPage.loadError') }}
      >
        <Alert variant="destructive">
          <TriangleAlertGlassIcon
            className="text-tone-warning"
            size="1.7em"
            aria-hidden="true"
          />
          <AlertDescription className="flex flex-wrap items-center gap-3">
            {t('aiAssistantPage.loadError')}
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                void providersQuery.refetch()
              }}
            >
              {t('aiAssistantPage.retry')}
            </Button>
          </AlertDescription>
        </Alert>
      </SettingsSection>
    )
  }

  const providers = providersQuery.data
  const config = configQuery.data
  const open = providers.find((p) => p.id === openId) ?? null

  function saveFallback(fallback: AiSelection[]) {
    routing.mutate(
      { fallback },
      {
        onError: (e) => {
          toast.add({ title: e.message, type: 'error' })
        },
      },
    )
  }

  const activeOwner = providers.find((p) => p.id === config?.active?.provider)
  const providersSummary = config?.active
    ? `${activeOwner?.label ?? config.active.provider}, ${config.active.model}`
    : t('aiAssistantPage.notConfigured')
  const fallbackCount = config?.fallback.length ?? 0

  return (
    <>
      <SettingsSection
        id="providers"
        icon={<BotGlassIcon size="1.4em" />}
        title={providersTitle}
        description={providersDescription}
        summary={providersSummary}
        keywords="model provider api key"
      >
        <div className="space-y-3 px-4 py-3">
          {!isRoot ? (
            <Alert>
              <LockGlassIcon size="1.4em" aria-hidden="true" />
              <AlertDescription>
                {t('aiAssistantPage.rootOnly')}
              </AlertDescription>
            </Alert>
          ) : null}
          <AiProviderGrid
            providers={providers}
            activeId={config?.active?.provider}
            onOpen={setOpenId}
          />
        </div>
      </SettingsSection>

      <SettingsSection
        id="fallback"
        icon={<LayersGlassIcon size="1.4em" />}
        title={t('aiAssistantPage.fallback.title')}
        description={t('aiAssistantPage.fallback.hint')}
        summary={t('aiAssistantPage.sections.fallback.summary', {
          ns: 'settingsSections',
          count: fallbackCount,
        })}
      >
        <div className="px-4 py-3">
          <AiFallbackList
            fallback={config?.fallback ?? []}
            providers={providers}
            canWrite={isRoot}
            pending={routing.isPending}
            onChange={saveFallback}
          />
        </div>
      </SettingsSection>

      <SettingsSection
        id="usage"
        icon={<BotGlassIcon size="1.4em" />}
        title={t('aiAssistantPage.usage.title')}
        summary={t('aiAssistantPage.sections.usage.summary', {
          ns: 'settingsSections',
        })}
        keywords="budget tokens limit"
      >
        <div className="px-4 py-3">
          <AiUsagePanel
            budget={config?.limits.monthly_token_budget}
            monthTotal={config?.token_usage_month}
          />
        </div>
      </SettingsSection>

      <AiProviderDrawer
        provider={open}
        onOpenChange={(next) => {
          if (!next) setOpenId(null)
        }}
        canWrite={isRoot}
        config={config}
      />
    </>
  )
}
