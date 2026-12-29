import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { methodSignal } from '../lib/apiRequest'

export interface AppCommand {
  name: string
  command?: string
  confirm: boolean
  run_ability: 'root' | 'deploy'
  can_run: boolean
}

export interface AppCommandRun {
  id: string
  actor?: string
  started_at: string
  exit_code: number
  output: string
  error?: string
}

function path(app: string, name?: string): string {
  const base = `/api/v1/apps/${encodeURIComponent(app)}/commands`
  return name ? `${base}/${encodeURIComponent(name)}` : base
}

async function call<T>(
  url: string,
  method = 'GET',
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const res = await fetch(url, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined,
    signal: methodSignal(method, signal),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `saved command failed: ${res.status}`),
    )
  }
  return (res.status === 204 ? undefined : await res.json()) as T
}

export function appCommandsQueryOptions(app: string) {
  return queryOptions({
    queryKey: ['apps', app, 'commands'] as const,
    queryFn: ({ signal }) =>
      call<AppCommand[]>(path(app), undefined, undefined, signal),
  })
}

export function appCommandRunsQueryOptions(app: string, name: string) {
  return queryOptions({
    queryKey: ['apps', app, 'commands', name, 'runs'] as const,
    queryFn: ({ signal }) =>
      call<AppCommandRun[]>(
        `${path(app, name)}/runs`,
        undefined,
        undefined,
        signal,
      ),
  })
}

export function useAppCommandActions(app: string) {
  const invalidate = [['apps', app, 'commands']]
  return {
    save: useApiMutation({
      fn: (c: {
        name: string
        command: string
        confirm: boolean
        run_ability: string
      }) =>
        call<AppCommand>(path(app, c.name), 'PUT', {
          command: c.command,
          confirm: c.confirm,
          run_ability: c.run_ability,
        }),
      invalidate,
    }),
    remove: useApiMutation({
      fn: (name: string) => call<void>(path(app, name), 'DELETE'),
      invalidate,
    }),
    run: useApiMutation({
      fn: (c: AppCommand) =>
        call<AppCommandRun>(`${path(app, c.name)}/run`, 'POST', {
          confirm: c.confirm ? c.name : '',
        }),
      invalidate,
      invalidateOnError: invalidate,
    }),
  }
}

// ref: ff7bde4feb1c
