import { TruncatedText } from '@/components/ui/TruncatedText'
import { Link } from '@tanstack/react-router'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  GaugeGlassIcon,
  LoaderCircleGlassIcon,
  MoonGlassIcon,
} from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { StatusBadge } from '@/components/ui/status-badge'
import { gpuSummary, modelPhase, nodeLabel } from '../lib/models'
import type { ModelResource } from '../types/models'
import { DeleteModelDialog } from './DeleteModelDialog'
import { ModelActions } from './ModelActions'
import { EndpointHealthBadge } from './models/EndpointHealthBadge'
import { ModelDownloadProgress } from './models/ModelDownloadProgress'
import { ClipReveal } from '@/components/ui/ClipReveal'

// Shared column grid between the sticky header (routes/models/index.tsx)
// and every row, so header labels line up with row content.
export const MODEL_LIST_GRID =
  'grid grid-cols-[minmax(0,1.2fr)_minmax(0,0.7fr)_minmax(0,1.6fr)_minmax(0,1fr)_minmax(0,2fr)_auto] items-center gap-3'

function ModelStatusBadge({ model }: { model: ModelResource }) {
  const { t } = useTranslation('models')
  switch (modelPhase(model)) {
    case 'ready':
      return (
        <StatusBadge
          variant="success"
          label={t('row.loaded')}
          icon={CircleCheckGlassIcon}
        />
      )
    case 'progress':
      return (
        <StatusBadge
          variant="warning"
          label={model.status.reason}
          icon={LoaderCircleGlassIcon}
        />
      )
    case 'deleting':
      return (
        <StatusBadge
          variant="muted"
          label={t('row.deleting')}
          icon={LoaderCircleGlassIcon}
        />
      )
    case 'idle':
      return (
        <StatusBadge
          variant="muted"
          label={t('row.idle')}
          icon={MoonGlassIcon}
        />
      )
    default:
      return (
        <StatusBadge
          variant="destructive"
          label={model.status.reason}
          icon={CircleAlertGlassIcon}
        />
      )
  }
}

export function ModelRow({ model }: { model: ModelResource }) {
  const { t } = useTranslation('models')
  const deleting = model.status.reason === 'Deleting'

  return (
    <div
      className={`${MODEL_LIST_GRID} h-full w-full border-b border-border px-4 py-3`}
    >
      <span className="min-w-0">
        <TruncatedText
          as={Link}
          tagProps={{
            to: '/models/$name',
            params: { name: model.name },
            search: { tab: 'overview' },
          }}
          text={model.name}
          className="text-sm font-medium text-foreground hover:underline"
        />
        <TruncatedText
          text={model.external ? model.external.base_url : model.model}
          className="font-mono text-xs text-muted-foreground"
        />
      </span>
      <span className="min-w-0">
        <Badge variant="outline" className="font-mono text-xs">
          {model.engine}
        </Badge>
        {model.compute === 'cpu' ? (
          <Badge variant="outline" className="ml-1 text-xs">
            CPU
          </Badge>
        ) : null}
      </span>
      <span className="min-w-0 text-xs text-muted-foreground">
        <TruncatedText
          text={
            model.external
              ? model.external.models.slice(0, 3).join(', ')
              : `${nodeLabel(model.node_id)}, ${gpuSummary(model)}`
          }
        />
        {model.endpoint_url ? (
          <TruncatedText text={model.endpoint_url} className="font-mono" />
        ) : null}
      </span>
      <span className="min-w-0">
        {model.external ? (
          <EndpointHealthBadge state={model.external.health.state} />
        ) : (
          <ModelStatusBadge model={model} />
        )}
      </span>
      <span className="min-w-0 truncate text-xs text-muted-foreground">
        <ClipReveal text={model.status.message} />
        {model.download && model.status.reason === 'Downloading' ? (
          <ModelDownloadProgress download={model.download} compact />
        ) : (
          model.status.message
        )}
      </span>
      <span className="flex items-center gap-1 justify-self-end">
        <ModelActions model={model} />
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={t('row.keysUsageOf', { name: model.name })}
          title={t('row.keysUsage')}
          disabled={deleting}
          render={
            <Link
              to="/models/$name"
              params={{ name: model.name }}
              search={{ tab: 'keys' }}
            />
          }
        >
          <GaugeGlassIcon size="1.4em" aria-hidden="true" />
        </Button>
        <DeleteModelDialog name={model.name} disabled={deleting} />
      </span>
    </div>
  )
}

export function ModelRowSkeleton() {
  return (
    <div
      className={`${MODEL_LIST_GRID} border-b border-border px-4 py-3`}
      aria-hidden="true"
    >
      <div className="h-4 w-32 animate-pulse motion-reduce:animate-none rounded bg-muted" />
      <div className="h-4 w-14 animate-pulse motion-reduce:animate-none rounded bg-muted" />
      <div className="h-4 w-40 animate-pulse motion-reduce:animate-none rounded bg-muted" />
      <div className="h-5 w-20 animate-pulse motion-reduce:animate-none rounded bg-muted" />
      <div className="h-4 w-48 animate-pulse motion-reduce:animate-none rounded bg-muted" />
      <div className="h-6 w-20 animate-pulse motion-reduce:animate-none rounded bg-muted" />
    </div>
  )
}
