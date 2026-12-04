// Text renderings of the topology graph (internal/api/topology_render.go).

import { ApiError, readErrorMessage } from '../lib/apiError'

export type TopologyTextFormat = 'mermaid' | 'dot'

// Without a project id the export covers everything the caller can read.
export async function fetchTopologyText(
  format: TopologyTextFormat,
  projectId?: string,
): Promise<string> {
  const base = projectId
    ? `/api/v1/projects/${encodeURIComponent(projectId)}/topology`
    : '/api/v1/topology'
  const res = await fetch(`${base}?format=${format}`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `topology export failed: ${res.status}`),
    )
  }
  return res.text()
}

// ref: 24cfe5af7727
