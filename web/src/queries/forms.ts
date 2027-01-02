// /api/v1/apps/{name}/forms (internal/api/forms_admin.go, forms_submissions.go):
// form definitions, their inbox, spam flags and CSV export.

import {
  infiniteQueryOptions,
  queryOptions,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { appKeys } from './apps'
import { batchState, useAppNames } from './appFanOut'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import type { FormSchema } from '../lib/formSnippet'

export interface AppForm {
  id: string
  app: string
  name: string
  redirect_url: string
  honeypot_field: string
  notify_channel_ids: string[]
  endpoint_path: string
  endpoint: string
  snippet: string
  snippets: { html: string; fetch: string; minimal: string }
  schema: FormSchema
  /** "local" means no public URL is configured and the endpoint only works from this machine. */
  endpoint_source: 'domain' | 'public_url' | 'local'
  submissions: number
  spam_submissions: number
  created_at: string
}

export interface FormsList {
  forms: AppForm[]
  retention_days: number
}

export interface FormSubmission {
  id: number
  fields: Record<string, string>
  spam: boolean
  test?: boolean
  spam_reason?: string
  created_at: string
}

export interface FormTestResult {
  submission_id: number
  spam: boolean
  fields: Record<string, string>
}

export interface FormSubmissionsPage {
  submissions: FormSubmission[]
  next_before: number
}

export type SpamFilter = 'all' | 'inbox' | 'spam'

export interface FormSettingsInput {
  redirect_url: string
  honeypot_field: string
  notify_channel_ids: string[]
}

const PAGE_SIZE = 50

export const formKeys = {
  fleet: [...appKeys.all, 'fleet', 'form-submissions'] as const,
  all: (app: string) => [...appKeys.detail(app), 'forms'] as const,
  list: (app: string) => [...appKeys.detail(app), 'forms'] as const,
  inbox: (app: string, form: string, q: string, spam: SpamFilter) =>
    [...appKeys.detail(app), 'forms', form, 'inbox', q, spam] as const,
}

function formsBase(app: string, form?: string): string {
  const base = `/api/v1/apps/${encodeURIComponent(app)}/forms`
  return form ? `${base}/${encodeURIComponent(form)}` : base
}

async function failure(res: Response, what: string): Promise<ApiError> {
  return new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

export function spamParam(filter: SpamFilter): string | undefined {
  if (filter === 'spam') return 'true'
  if (filter === 'inbox') return 'false'
  return undefined
}

export function submissionsQuery(
  q: string,
  spam: SpamFilter,
  before?: number,
  limit = PAGE_SIZE,
): string {
  const p = new URLSearchParams()
  if (q.trim()) p.set('q', q.trim())
  const s = spamParam(spam)
  if (s) p.set('spam', s)
  if (before) p.set('before', String(before))
  p.set('limit', String(limit))
  return p.toString()
}

export function formsQueryOptions(app: string) {
  return queryOptions({
    queryKey: formKeys.list(app),
    queryFn: async ({ signal }): Promise<FormsList> => {
      return apiRequest<FormsList>(formsBase(app), {
        fallbackMessage: 'fetch forms failed',
        signal,
      })
    },
  })
}

export function useAppForms(app: string) {
  return useQuery(formsQueryOptions(app))
}

export function inboxQueryOptions(
  app: string,
  form: string,
  q: string,
  spam: SpamFilter,
) {
  return infiniteQueryOptions({
    queryKey: formKeys.inbox(app, form, q, spam),
    initialPageParam: 0,
    queryFn: async ({ signal, pageParam }): Promise<FormSubmissionsPage> => {
      return apiRequest<FormSubmissionsPage>(
        `${formsBase(app, form)}/submissions?${submissionsQuery(q, spam, pageParam)}`,
        { fallbackMessage: 'fetch submissions failed', signal },
      )
    },
    getNextPageParam: (last) =>
      last.next_before > 0 ? last.next_before : undefined,
  })
}

export function useFormInbox(
  app: string,
  form: string,
  q: string,
  spam: SpamFilter,
) {
  return useInfiniteQuery(inboxQueryOptions(app, form, q, spam))
}

async function send(
  url: string,
  method: string,
  body?: unknown,
): Promise<Response> {
  const res = await fetch(url, {
    method,
    headers:
      body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (!res.ok) throw await failure(res, 'forms request')
  return res
}

function submissionUrl(app: string, form: string, id: number): string {
  return `${formsBase(app, form)}/submissions/${id}`
}

export async function setSubmissionSpam(
  app: string,
  form: string,
  id: number,
  spam: boolean,
): Promise<void> {
  await send(`${submissionUrl(app, form, id)}/spam`, 'PUT', { spam })
}

export async function deleteSubmission(
  app: string,
  form: string,
  id: number,
): Promise<void> {
  await send(submissionUrl(app, form, id), 'DELETE')
}

// There is no GET by id: the newest row older than id+1 is this one if it still exists.
export async function readSubmission(
  app: string,
  form: string,
  id: number,
): Promise<FormSubmission | null> {
  const res = await send(
    `${formsBase(app, form)}/submissions?${submissionsQuery('', 'all', id + 1, 1)}`,
    'GET',
  )
  const page = (await res.json()) as FormSubmissionsPage
  return page.submissions?.find((s) => s.id === id) ?? null
}

export function useFormActions(app: string) {
  const qc = useQueryClient()
  const refresh = () => qc.invalidateQueries({ queryKey: formKeys.all(app) })
  const create = useMutation<AppForm, ApiError, string>({
    mutationFn: async (name) =>
      (await (await send(formsBase(app), 'POST', { name })).json()) as AppForm,
    onSuccess: refresh,
  })
  const save = useMutation<
    AppForm,
    ApiError,
    { form: string; input: FormSettingsInput }
  >({
    mutationFn: async ({ form, input }) =>
      (await (
        await send(formsBase(app, form), 'PUT', input)
      ).json()) as AppForm,
    onSuccess: refresh,
  })
  const remove = useMutation<void, ApiError, string>({
    mutationFn: async (form) => {
      await send(formsBase(app, form), 'DELETE')
    },
    onSuccess: refresh,
  })
  const setSpam = useMutation<
    void,
    ApiError,
    { form: string; id: number; spam: boolean }
  >({
    mutationFn: ({ form, id, spam }) => setSubmissionSpam(app, form, id, spam),
    onSuccess: refresh,
  })
  const saveFields = useMutation<
    AppForm,
    ApiError,
    { form: string; schema: FormSchema }
  >({
    mutationFn: async ({ form, schema }) =>
      (await (
        await send(`${formsBase(app, form)}/fields`, 'PUT', schema)
      ).json()) as AppForm,
    onSuccess: refresh,
  })
  const sendTest = useMutation<FormTestResult, ApiError, string>({
    mutationFn: async (form) =>
      (await (
        await send(`${formsBase(app, form)}/test`, 'POST')
      ).json()) as FormTestResult,
    onSuccess: refresh,
  })
  return {
    create,
    save,
    saveFields,
    sendTest,
    remove,
    setSpam,
  }
}

export function exportUrl(
  app: string,
  form: string,
  q: string,
  spam: SpamFilter,
): string {
  const p = new URLSearchParams()
  if (q.trim()) p.set('q', q.trim())
  const s = spamParam(spam)
  if (s) p.set('spam', s)
  const qs = p.toString()
  return `${formsBase(app, form)}/export${qs ? `?${qs}` : ''}`
}

export interface FleetSubmission extends FormSubmission {
  app: string
  form: string
}

const FLEET_LIMIT = 200

// Submissions are personal data: nothing here stays cached after the page closes.
const FLEET_CACHE = { retry: false, gcTime: 0, staleTime: 60_000 } as const

// Newest first across every app, spam left out.
export function useFleetSubmissions() {
  const { apps, names } = useAppNames()
  const fleet = useQuery({
    ...FLEET_CACHE,
    queryKey: formKeys.fleet,
    queryFn: ({ signal }) =>
      apiRequest<{ submissions: FleetSubmission[]; denied: boolean }>(
        `/api/v1/apps-form-submissions?limit=${FLEET_LIMIT}`,
        { fallbackMessage: 'fetch submissions failed', signal },
      ),
  })
  return {
    apps,
    submissions: fleet.data?.submissions ?? [],
    // The form list is readable without sensitive read, the entries are not.
    denied: fleet.data?.denied ?? false,
    state: batchState(fleet, names.length),
  }
}
