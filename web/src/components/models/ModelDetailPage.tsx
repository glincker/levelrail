import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowLeftGlassIcon } from '@thesvg/ui-react'
import { StatusPill } from '@/components/kit'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ApiError } from '../../lib/apiError'
import {
  MODEL_TABS,
  modelStatusLabel,
  modelTone,
  parseModelTab,
  type ModelTab,
} from '../../lib/modelPresentation'
import { useModel } from '../../queries/models'
import { DeleteModelDialog } from '../DeleteModelDialog'
import { LiveModelLogViewer } from '../LiveModelLogViewer'
import { ModelActions } from '../ModelActions'
import { ModelKeysPanel } from '../ModelKeysPanel'
import { ModelUsageCard } from '../ModelUsageCard'
import { EndpointHealthBadge } from './EndpointHealthBadge'
import { ModelLogSearch } from './ModelLogSearch'
import { ModelOverviewTab } from './ModelOverviewTab'

export function ModelDetailPage({
  name,
  tab,
  onTabChange,
}: {
  name: string
  tab: ModelTab
  onTabChange: (tab: ModelTab) => void
}) {
  const { t } = useTranslation('models')
  const { data: model, error } = useModel(name)
  const back = (
    <Link
      to="/models"
      className="inline-flex items-center gap-1 text-sm text-muted-foreground hover:text-foreground"
    >
      <ArrowLeftGlassIcon aria-hidden="true" className="size-5" />
      {t('list.title')}
    </Link>
  )
  // A finished delete leaves stale data behind, so say the model is gone.
  if (error instanceof ApiError && error.status === 404) {
    return (
      <div className="space-y-4">
        {back}
        <Alert>
          <AlertDescription>{t('detail.gone', { name })}</AlertDescription>
        </Alert>
      </div>
    )
  }
  if (!model) return null
  const deleting = model.status.reason === 'Deleting'
  return (
    <div className="space-y-6">
      {back}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <h1 className="text-lg font-semibold text-foreground">
            {model.name}
          </h1>
          <Badge variant="outline" className="font-mono text-xs">
            {model.engine}
          </Badge>
          {model.external ? (
            <EndpointHealthBadge
              state={model.external.health.state}
              latencyMs={model.external.health.latency_ms}
            />
          ) : (
            <StatusPill
              tone={modelTone(model)}
              label={
                model.status.ready ? t('row.loaded') : modelStatusLabel(model)
              }
              live={!model.status.ready && !deleting}
            />
          )}
        </div>
        <div className="flex items-center gap-1">
          <ModelActions model={model} />
          <DeleteModelDialog name={model.name} disabled={deleting} />
        </div>
      </div>
      <Tabs
        value={tab}
        onValueChange={(v) => {
          onTabChange(parseModelTab(v))
        }}
      >
        <TabsList variant="line">
          {MODEL_TABS.map((id) => (
            <TabsTrigger key={id} value={id}>
              {t(`detail.tabs.${id}`)}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value="overview" className="pt-4">
          <ModelOverviewTab model={model} />
        </TabsContent>
        <TabsContent value="keys" className="pt-4">
          <ModelKeysPanel modelName={model.name} baseUrl={model.endpoint_url} />
        </TabsContent>
        <TabsContent value="usage" className="pt-4">
          <ModelUsageCard modelName={model.name} />
        </TabsContent>
        <TabsContent value="logs" className="pt-4">
          {tab === 'logs' ? (
            <div className="space-y-6">
              <LiveModelLogViewer modelName={model.name} />
              <ModelLogSearch modelName={model.name} />
            </div>
          ) : null}
        </TabsContent>
      </Tabs>
    </div>
  )
}
