import { keepPreviousData, useQuery } from '@tanstack/react-query'
import {
  pipelineTestsQuery,
  type PipelineTestsSearch,
} from '../lib/pipelineTestsSearch'
import type {
  PipelineTestDetail,
  PipelineTestMute,
  PipelineTestPage,
} from '../types/pipelineTests'
import { jsonInit, pipelineKeys, requestJson } from './pipelines'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

function base(app: string, pipeline: string): string {
  return `/api/v1/apps/${encodeURIComponent(app)}/pipelines/${encodeURIComponent(pipeline)}/tests`
}

export function usePipelineTests(
  app: string,
  pipeline: string,
  search: PipelineTestsSearch,
) {
  const query = pipelineTestsQuery(search)
  return useQuery({
    queryKey: [...pipelineKeys.detail(app, pipeline), 'tests', query],
    queryFn: ({ signal }) =>
      requestJson<PipelineTestPage>(
        `${base(app, pipeline)}?${query}`,
        'fetch test history',
        { signal: readSignal(signal) },
      ),
    placeholderData: keepPreviousData,
  })
}

export function usePipelineTest(
  app: string,
  pipeline: string,
  id: number,
  ref?: string,
) {
  const query = ref ? `?ref=${encodeURIComponent(ref)}` : ''
  return useQuery({
    queryKey: [...pipelineKeys.detail(app, pipeline), 'test', id, query],
    queryFn: ({ signal }) =>
      requestJson<PipelineTestDetail>(
        `${base(app, pipeline)}/${id}${query}`,
        'fetch test',
        { signal: readSignal(signal) },
      ),
  })
}

export function useMutePipelineTest(app: string, pipeline: string) {
  return useApiMutation({
    invalidate: [pipelineKeys.detail(app, pipeline)],
    fn: ({
      testId,
      reason,
      days,
    }: {
      testId: number
      reason: string
      days: number
    }) =>
      requestJson<PipelineTestMute>(
        `${base(app, pipeline)}/${testId}/mute`,
        'mute test',
        jsonInit('POST', { reason, days }),
      ),
  })
}

export function useUnmutePipelineTest(app: string, pipeline: string) {
  return useApiMutation({
    invalidate: [pipelineKeys.detail(app, pipeline)],
    fn: (muteId: number) =>
      requestJson<void>(
        `${base(app, pipeline).replace(/tests$/, 'test-mutes')}/${muteId}`,
        'remove mute',
        { method: 'DELETE' },
      ),
  })
}

// ref: b238cc95fcb0
