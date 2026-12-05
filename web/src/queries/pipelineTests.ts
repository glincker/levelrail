import { keepPreviousData, useQuery } from '@tanstack/react-query'
import {
  pipelineTestsQuery,
  type PipelineTestsSearch,
} from '../lib/pipelineTestsSearch'
import type {
  PipelineTestDetail,
  PipelineTestPage,
} from '../types/pipelineTests'
import { pipelineKeys, requestJson } from './pipelines'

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
    queryFn: () =>
      requestJson<PipelineTestPage>(
        `${base(app, pipeline)}?${query}`,
        'fetch test history',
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
    queryFn: () =>
      requestJson<PipelineTestDetail>(
        `${base(app, pipeline)}/${id}${query}`,
        'fetch test',
      ),
  })
}

// ref: b238cc95fcb0
