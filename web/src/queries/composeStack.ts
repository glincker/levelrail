// Compose stacks: status, history, rollback, redeploy, teardown, the
// import preview and manifest template installs (internal/api/routes_compose.go).

import {
  keepPreviousData,
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'
import type { ComposeDeployResponse } from './compose'
import type {
  ComposeDownResult,
  ComposePreview,
  ComposeRevision,
  ComposeStack,
  TemplateInstallInput,
  TemplateInstallPlan,
  TemplateProtection,
} from '../types/compose'
import type { PortChoice } from '../types/composeChoices'
import { pollMs } from '../lib/pollTier'
import { readSignal } from '../lib/apiRequest'
import { throwIfHeld } from '../lib/heldAction'

export const composeKeys = {
  all: ['compose'] as const,
  stack: (appId: string) => [...composeKeys.all, 'stack', appId] as const,
  revisions: (appId: string) =>
    [...composeKeys.all, 'revisions', appId] as const,
  choices: (appId: string) => [...composeKeys.all, 'choices', appId] as const,
  preview: (body: string, profiles: string) =>
    [...composeKeys.all, 'preview', profiles, body] as const,
}

async function request<T>(
  path: string,
  init: RequestInit,
  fallback: string,
): Promise<T> {
  const res = await fetch(path, init)
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res, fallback))
  }
  const body = (await res.json()) as T
  throwIfHeld(res.status, body)
  return body
}

// Choices travel beside the YAML in a JSON envelope.
export function composeBody(yaml: string, choices: PortChoice[] = []) {
  const envelope = choices.length > 0
  return {
    headers: {
      'Content-Type': envelope ? 'application/json' : 'text/yaml',
    },
    body: envelope ? JSON.stringify({ compose_yaml: yaml, choices }) : yaml,
  }
}

const appPath = (appId: string) =>
  `/api/v1/apps/${encodeURIComponent(appId)}/compose`

export function composeStackQueryOptions(appId: string) {
  return queryOptions({
    queryKey: composeKeys.stack(appId),
    queryFn: ({ signal }) =>
      request<ComposeStack>(
        appPath(appId),
        { signal: readSignal(signal) },
        'load compose stack failed',
      ),
    refetchInterval: pollMs('steady'),
  })
}

// 404 means the app was not deployed from a compose file: the panel hides.
export function useComposeStack(appId: string | undefined) {
  return useQuery({
    ...composeStackQueryOptions(appId ?? ''),
    enabled: !!appId,
    retry: (count, err) =>
      !(err instanceof ApiError && err.status === 404) && count < 2,
  })
}

export function useComposeRevisions(appId: string, enabled: boolean) {
  return useQuery({
    queryKey: composeKeys.revisions(appId),
    queryFn: async ({ signal }) =>
      (
        await request<{ revisions: ComposeRevision[] }>(
          `${appPath(appId)}/revisions`,
          { signal: readSignal(signal) },
          'load compose revisions failed',
        )
      ).revisions,
    enabled,
  })
}

export function useComposeRevision(appId: string, revision?: number) {
  return useQuery({
    queryKey: [...composeKeys.revisions(appId), revision] as const,
    queryFn: ({ signal }) =>
      request<ComposeRevision>(
        `${appPath(appId)}/revisions/${String(revision)}`,
        { signal: readSignal(signal) },
        'load compose revision failed',
      ),
    enabled: revision !== undefined,
  })
}

export function useComposePreview(
  body: string,
  profiles: string[],
  app?: string,
  choices: PortChoice[] = [],
) {
  const joined = profiles.join(',')
  const params = new URLSearchParams()
  if (joined) params.set('profiles', joined)
  if (app) params.set('app', app)
  const query = params.toString()
  return useQuery({
    queryKey: [
      ...composeKeys.preview(body, joined),
      app ?? '',
      JSON.stringify(choices),
    ],
    queryFn: ({ signal }) =>
      request<ComposePreview>(
        `/api/v1/compose/preview${query ? `?${query}` : ''}`,
        {
          method: 'POST',
          ...composeBody(body, choices),
          signal,
        },
        'preview compose failed',
      ),
    enabled: body.trim().length > 0,
    // Keeps the port rows mounted while an answer is being checked.
    placeholderData: keepPreviousData,
    staleTime: 30_000,
  })
}

export function useComposeChoices(appId: string, enabled: boolean) {
  return useQuery({
    queryKey: composeKeys.choices(appId),
    queryFn: async ({ signal }) =>
      (
        await request<{ choices: PortChoice[] | null }>(
          `${appPath(appId)}/choices`,
          { signal: readSignal(signal) },
          'load port choices failed',
        )
      ).choices ?? [],
    enabled,
  })
}

// Saving redeploys the latest revision with the new answers.
export function useSetComposeChoices(appId: string) {
  return useStackMutation((choices: PortChoice[]) =>
    request<ComposeDeployResponse>(
      `${appPath(appId)}/choices`,
      {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ choices }),
      },
      'save port choices failed',
    ),
  )
}

function useStackMutation<TVars, TResult>(
  fn: (vars: TVars) => Promise<TResult>,
) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: fn,
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: composeKeys.all })
      void queryClient.invalidateQueries({ queryKey: appKeys.all })
    },
  })
}

export function useRedeployCompose(appId: string) {
  return useStackMutation((service?: string) =>
    request<{ restarted: string[] }>(
      `${appPath(appId)}/redeploy`,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(service ? { service } : {}),
      },
      'redeploy failed',
    ),
  )
}

export type ComposeServiceVerb = 'start' | 'stop' | 'restart'

export function useComposeServiceAction(appId: string) {
  return useStackMutation(
    async (vars: { service: string; verb: ComposeServiceVerb }) => {
      const res = await fetch(
        `${appPath(appId)}/services/${encodeURIComponent(vars.service)}/${vars.verb}`,
        { method: 'POST' },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `${vars.verb} failed`),
        )
      }
    },
  )
}

export function useRollbackCompose(appId: string) {
  return useStackMutation((revision?: number) =>
    request<{ rolled_back_to: number; deploy: ComposeDeployResponse }>(
      `${appPath(appId)}/rollback`,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(revision ? { revision } : {}),
      },
      'rollback failed',
    ),
  )
}

export function useComposeDown(appId: string) {
  return useStackMutation((removeVolumes: boolean) =>
    request<ComposeDownResult>(
      `${appPath(appId)}${removeVolumes ? '?volumes=true' : ''}`,
      { method: 'DELETE' },
      'tear down failed',
    ),
  )
}

export function useInstallTemplate(templateId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (input: TemplateInstallInput) =>
      request<
        ComposeDeployResponse & {
          protection?: TemplateProtection
          host_warnings?: string[]
        }
      >(
        `/api/v1/service-templates/${encodeURIComponent(templateId)}/install`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(input),
        },
        'install failed',
      ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: appKeys.list() })
      void queryClient.invalidateQueries({ queryKey: composeKeys.all })
    },
  })
}

// Dry run of an install with protection: the plan route never changes anything.
export function usePlanTemplateInstall(templateId: string) {
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (input: TemplateInstallInput) =>
      request<TemplateInstallPlan>(
        `/api/v1/service-templates/${encodeURIComponent(templateId)}/install/plan`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(input),
        },
        'plan install failed',
      ),
  })
}
