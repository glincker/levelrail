// Artifacts and inbound webhook triggers of a pipeline
// (internal/api/pipelines_artifacts.go and pipelines_webhook.go).

import {
  useMutation,
  keepPreviousData,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type {
  PipelineArtifact,
  PipelineRun,
  PipelineWebhook,
  PipelineWebhookDelivery,
  PipelineWebhookRequest,
} from '../types/pipelines'
import { jsonInit, pipelineKeys, requestJson } from './pipelines'
import { useApiMutation } from './useApiMutation'
import { runUrl, type RunTarget } from '../lib/pipelineScope'
import { readSignal } from '../lib/apiRequest'

function base(app: string): string {
  return `/api/v1/apps/${encodeURIComponent(app)}`
}

export const pipelineExtraKeys = {
  artifacts: (app: RunTarget, runId: string) =>
    [...pipelineKeys.all(app), 'artifacts', runId] as const,
  webhook: (app: string, name: string) =>
    [...pipelineKeys.all(app), 'webhook', name] as const,
  deliveries: (app: string, name: string) =>
    [...pipelineKeys.all(app), 'webhook-deliveries', name] as const,
}

export function artifactDownloadUrl(
  app: RunTarget,
  runId: string,
  artifactId: string,
): string {
  return `${runUrl(app, runId)}/artifacts/${encodeURIComponent(artifactId)}/download`
}

// revision changes as jobs finish, so artifacts stored later are fetched.
export function usePipelineArtifacts(
  app: RunTarget,
  runId: string,
  revision = '',
) {
  return useQuery({
    queryKey: [...pipelineExtraKeys.artifacts(app, runId), revision],
    placeholderData: keepPreviousData,
    queryFn: ({ signal }) =>
      requestJson<PipelineArtifact[]>(
        `${runUrl(app, runId)}/artifacts`,
        'fetch pipeline artifacts',
        { signal: readSignal(signal) },
      ),
  })
}

export interface ArtifactFiles {
  files: { path: string; size_bytes: number }[]
  truncated: boolean
}

export interface ArtifactPreview {
  path: string
  size_bytes: number
  kind: 'text' | 'image'
  content_type: string
  truncated: boolean
  text?: string
  /** Base64 image bytes. */
  data?: string
}

export function useArtifactFiles(
  app: RunTarget,
  runId: string,
  artifactId: string,
) {
  return useQuery({
    queryKey: [...pipelineExtraKeys.artifacts(app, runId), 'files', artifactId],
    queryFn: ({ signal }) =>
      requestJson<ArtifactFiles>(
        `${artifactDownloadUrl(app, runId, artifactId)}?view=files`,
        'list artifact files',
        { signal: readSignal(signal) },
      ),
  })
}

export function useArtifactPreview(
  app: RunTarget,
  runId: string,
  artifactId: string,
  path: string,
) {
  return useQuery({
    enabled: path !== '',
    retry: false,
    // Previews can be megabytes, so they are dropped soon after closing.
    gcTime: 0,
    queryKey: [
      ...pipelineExtraKeys.artifacts(app, runId),
      'preview',
      artifactId,
      path,
    ],
    queryFn: ({ signal }) =>
      requestJson<ArtifactPreview>(
        `${artifactDownloadUrl(app, runId, artifactId)}?file=${encodeURIComponent(path)}`,
        'preview artifact file',
        { signal: readSignal(signal) },
      ),
  })
}

function webhookPath(app: string, name: string): string {
  return `${base(app)}/pipelines/${encodeURIComponent(name)}/webhook`
}

export function usePipelineWebhook(app: string, name: string, enabled = true) {
  return useQuery({
    enabled,
    queryKey: pipelineExtraKeys.webhook(app, name),
    queryFn: ({ signal }) =>
      requestJson<PipelineWebhook>(
        webhookPath(app, name),
        'fetch pipeline webhook',
        { signal: readSignal(signal) },
      ),
  })
}

export function usePipelineWebhookDeliveries(
  app: string,
  name: string,
  enabled = true,
) {
  return useQuery({
    enabled,
    queryKey: pipelineExtraKeys.deliveries(app, name),
    queryFn: ({ signal }) =>
      requestJson<PipelineWebhookDelivery[]>(
        `${webhookPath(app, name)}/deliveries`,
        'fetch webhook deliveries',
        { signal: readSignal(signal) },
      ),
  })
}

export function useSetPipelineWebhook(app: string, name: string) {
  return useApiMutation({
    fn: (req: PipelineWebhookRequest) =>
      requestJson<PipelineWebhook>(
        webhookPath(app, name),
        'update pipeline webhook',
        jsonInit('PUT', req),
      ),
    invalidate: [pipelineExtraKeys.webhook(app, name)],
  })
}

export function useRotatePipelineWebhook(app: string, name: string) {
  return useApiMutation({
    fn: () =>
      requestJson<PipelineWebhook>(
        `${webhookPath(app, name)}/rotate`,
        'rotate pipeline webhook',
        jsonInit('POST'),
      ),
    invalidate: [pipelineExtraKeys.webhook(app, name)],
  })
}

export function useDeletePipelineWebhook(app: string, name: string) {
  return useApiMutation({
    fn: () =>
      requestJson<void>(
        webhookPath(app, name),
        'delete pipeline webhook',
        jsonInit('DELETE'),
      ),
    invalidate: [pipelineExtraKeys.webhook(app, name)],
  })
}

export function useReplayWebhookDelivery(app: string, name: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (deliveryId: string) =>
      requestJson<PipelineRun>(
        `${webhookPath(app, name)}/deliveries/${encodeURIComponent(deliveryId)}/replay`,
        'replay webhook delivery',
        jsonInit('POST'),
      ),
    onSuccess: () => {
      void qc.invalidateQueries({
        queryKey: pipelineExtraKeys.deliveries(app, name),
      })
      return qc.invalidateQueries({ queryKey: pipelineKeys.runs(app) })
    },
  })
}
