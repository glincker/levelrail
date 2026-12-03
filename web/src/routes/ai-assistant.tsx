import { lazy, Suspense } from 'react'
import { useSuspenseQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { devModeQueryOptions } from '../queries/devMode'
import { createFileRoute, Link } from '@tanstack/react-router'
import { BotGlassIcon, SettingsGlassIcon } from '@thesvg/ui-react'
import {
  aiAssistantSettingsQueryOptions,
  useAiAssistantSettings,
} from '../queries/aiAssistantSettings'
import { AiChatPanel } from '../components/AiChatPanel'
import { DemoGate } from '@/components/demo/DemoUnavailable'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Skeleton } from '@/components/ui/skeleton'
import { PageHeader } from '@/components/shell/PageHeader'

const AiAssistantOff = lazy(() =>
  import('../components/AiAssistantOff').then((m) => ({
    default: m.AiAssistantOff,
  })),
)

export const Route = createFileRoute('/ai-assistant')({
  // The settings routes answer 404 while the feature is off, so only load them when on.
  loader: async ({ context: { queryClient } }) => {
    const mode = await queryClient.ensureQueryData(devModeQueryOptions())
    if (mode.experimental.includes('ai-chat')) {
      await queryClient.ensureQueryData(aiAssistantSettingsQueryOptions())
    }
  },
  component: AiAssistantPage,
  pendingComponent: AiAssistantSkeleton,
})

function AiAssistantPage() {
  const { t } = useTranslation('aiAssistant')
  const { data: mode } = useSuspenseQuery(devModeQueryOptions())
  const enabled = mode.experimental.includes('ai-chat')

  return (
    <div className="flex h-[calc(100vh-8rem)] flex-col gap-4">
      <PageHeader title={t('page.title')} description={t('page.description')} />

      <DemoGate reason="ai">
        {enabled ? (
          <AssistantOn />
        ) : (
          <Suspense fallback={<Skeleton className="h-32 w-full" />}>
            <AiAssistantOff />
          </Suspense>
        )}
      </DemoGate>
    </div>
  )
}

function AssistantOn() {
  const { t } = useTranslation('aiAssistant')
  const { data: settings } = useAiAssistantSettings()
  return settings.configured ? (
    <AiChatPanel />
  ) : (
    <EmptyState
      icon={<BotGlassIcon className="size-6" />}
      title={t('page.noProvider')}
      description={t('page.noProviderBody')}
      action={
        <Button size="sm" render={<Link to="/settings/ai-assistant" />}>
          <SettingsGlassIcon size="1.4em" />
          {t('page.configure')}
        </Button>
      }
      className="flex-1"
    />
  )
}

// The chat transcript itself isn't worth faking message-by-message, so
// this mirrors just the outer chrome: header, a flex-1 body, composer bar.
function AiAssistantSkeleton() {
  return (
    <div
      className="flex h-[calc(100vh-8rem)] flex-col gap-4"
      aria-hidden="true"
    >
      <div className="space-y-2">
        <Skeleton className="h-6 w-32" />
        <Skeleton className="h-4 w-80" />
      </div>
      <div className="flex-1 rounded-lg border border-border" />
      <Skeleton className="h-16 w-full rounded-md" />
    </div>
  )
}
