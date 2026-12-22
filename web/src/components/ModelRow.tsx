import { TruncatedText } from '@/components/ui/TruncatedText'
import { Link } from '@tanstack/react-router'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  GaugeGlassIcon,
  KeyGlassIcon,
  LoaderCircleGlassIcon,
  MoonGlassIcon,
  RotateCwGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { StatusBadge } from '@/components/ui/status-badge'
import { toast } from '@/components/ui/toast'
import { gpuSummary, modelPhase, nodeLabel } from '../lib/models'
import { useRestartModel, useRotateModelApiKey } from '../queries/models'
import type { ModelResource } from '../types/models'
import { DeleteModelDialog } from './DeleteModelDialog'
import { ModelKeyRevealDialog } from './ModelKeyRevealDialog'
import { EndpointHealthBadge } from './models/EndpointHealthBadge'
import { ModelDownloadProgress } from './models/ModelDownloadProgress'
import { useState } from 'react'
import { ClipReveal } from '@/components/ui/ClipReveal'

// Shared column grid between the sticky header (routes/models/index.tsx)
// and every row, so header labels line up with row content.
export const MODEL_LIST_GRID =
  'grid grid-cols-[minmax(0,1.2fr)_minmax(0,0.7fr)_minmax(0,1.6fr)_minmax(0,1fr)_minmax(0,2fr)_auto] items-center gap-3'

function ModelStatusBadge({ model }: { model: ModelResource }) {
  switch (modelPhase(model)) {
    case 'ready':
      return (
        <StatusBadge
          variant="success"
          label="Loaded"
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
          label="Deleting"
          icon={LoaderCircleGlassIcon}
        />
      )
    case 'idle':
      return <StatusBadge variant="muted" label="Idle" icon={MoonGlassIcon} />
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
  const restart = useRestartModel()
  const rotate = useRotateModelApiKey()
  const [newKey, setNewKey] = useState<string | null>(null)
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
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={`Restart ${model.name}`}
          title="Restart"
          disabled={deleting || restart.isPending}
          onClick={() => {
            restart.mutate(model.name, {
              onSuccess: () => {
                toast.add({
                  title: `Restarting ${model.name}.`,
                  type: 'success',
                })
              },
              onError: (error) => {
                toast.add({
                  title: 'Could not restart model.',
                  description: error.message,
                  type: 'error',
                })
              },
            })
          }}
        >
          <RotateCwGlassIcon size="1.4em" aria-hidden="true" />
        </Button>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={`Rotate API key of ${model.name}`}
          title="Rotate API key"
          disabled={deleting || rotate.isPending}
          onClick={() => {
            rotate.mutate(model.name, {
              onSuccess: (res) => {
                setNewKey(res.api_key)
              },
              onError: (error) => {
                toast.add({
                  title: 'Could not rotate the API key.',
                  description: error.message,
                  type: 'error',
                })
              },
            })
          }}
        >
          <KeyGlassIcon size="1.4em" aria-hidden="true" />
        </Button>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={`Keys and usage of ${model.name}`}
          title="Keys and usage"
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
      {newKey ? (
        <ModelKeyRevealDialog
          modelName={model.name}
          apiKey={newKey}
          baseUrl={model.endpoint_url}
          onClose={() => {
            setNewKey(null)
          }}
        />
      ) : null}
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
