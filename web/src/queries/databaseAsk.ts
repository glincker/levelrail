// Fetchers and hooks for asking a database a question in plain language
// (internal/api/database_ask.go). The answer is SQL text; nothing here runs it.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { databaseViewerKeys } from './databaseViewer'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'
import { useInvalidatingMutation } from '../lib/useInvalidatingMutation'

export interface DatabaseAskStatus {
  enabled: boolean
  database_enabled: boolean
  configured: boolean
  supported: boolean
  provider?: string
  model?: string
  sends: string[]
  max_question_chars: number
}

export interface DatabaseAskAnswer {
  reason: string
  sql?: string
  message?: string
  provider?: string
  tables: number
  truncated: boolean
}

const url = (name: string) =>
  `/api/v1/databases/${encodeURIComponent(name)}/ask`

const askKey = (name: string) =>
  [...databaseViewerKeys.all(name), 'ask'] as const

async function request<T>(name: string, init: RequestInit): Promise<T> {
  const res = await fetch(url(name), init)
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res, 'question'))
  }
  return (await res.json()) as T
}

const jsonBody = (method: 'POST' | 'PUT', body: unknown): RequestInit => ({
  method,
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify(body),
})

export function useDatabaseAskStatus(name: string) {
  return useQuery(
    queryOptions({
      queryKey: askKey(name),
      queryFn: ({ signal }) =>
        request<DatabaseAskStatus>(name, { signal: readSignal(signal) }),
      retry: false,
    }),
  )
}

export function useSetDatabaseAsk(name: string) {
  return useInvalidatingMutation<DatabaseAskStatus, boolean>({
    mutationFn: (enabled) =>
      request<DatabaseAskStatus>(name, jsonBody('PUT', { enabled })),
    invalidate: () => [askKey(name)],
  })
}

export function useAskDatabase(name: string) {
  return useApiMutation<DatabaseAskAnswer, string>({
    fn: (question) =>
      request<DatabaseAskAnswer>(name, jsonBody('POST', { question })),
    invalidate: [],
  })
}
