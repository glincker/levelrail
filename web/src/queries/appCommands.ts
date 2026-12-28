import {
  queryOptions,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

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
): Promise<T> {
  const res = await fetch(url, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined,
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
    queryFn: () => call<AppCommand[]>(path(app)),
  })
}

export function appCommandRunsQueryOptions(app: string, name: string) {
  return queryOptions({
    queryKey: ['apps', app, 'commands', name, 'runs'] as const,
    queryFn: () => call<AppCommandRun[]>(`${path(app, name)}/runs`),
  })
}

export function useAppCommandActions(app: string) {
  const client = useQueryClient()
  const refresh = () =>
    client.invalidateQueries({ queryKey: ['apps', app, 'commands'] })
  return {
    save: useMutation({
      mutationFn: (c: {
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
      onSuccess: refresh,
    }),
    remove: useMutation({
      mutationFn: (name: string) => call<void>(path(app, name), 'DELETE'),
      onSuccess: refresh,
    }),
    run: useMutation({
      mutationFn: (c: AppCommand) =>
        call<AppCommandRun>(`${path(app, c.name)}/run`, 'POST', {
          confirm: c.confirm ? c.name : '',
        }),
      onSettled: refresh,
    }),
  }
}
