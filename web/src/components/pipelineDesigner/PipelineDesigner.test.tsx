import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { jobLine, layoutDesign } from '../../lib/pipelineDesign'
import type { PipelineDefinitionGraphData } from '../../types/pipelines'
import PipelineDesigner from './PipelineDesigner'

const graph: PipelineDefinitionGraphData = {
  stages: ['build', 'ship'],
  nodes: [
    {
      key: 'compile',
      name: 'compile',
      stage: 'build',
      depth: 0,
      needs: [],
      steps: ['make'],
    },
    {
      key: 'deploy',
      name: 'deploy',
      stage: 'ship',
      depth: 0,
      needs: [],
      steps: ['approval'],
    },
  ],
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('pipeline design', () => {
  it('places a later stage after the earlier one without explicit needs', () => {
    const layout = layoutDesign(graph)
    expect(layout.nodes.map((n) => n.column)).toEqual([0, 1])
    expect(layout.nodes[1]?.waitsFor).toEqual(['compile'])
    expect(layout.stages.map((s) => s.name)).toEqual(['build', 'ship'])
    expect(layout.edges).toEqual([])
  })

  it('finds the line a job is declared on', () => {
    const yaml = 'version: 1\njobs:\n  a:\n    env:\n      b: x\n  b:\n'
    expect(jobLine(yaml, 'b')).toBe(6)
    expect(jobLine(yaml, 'missing')).toBe(0)
  })

  it('draws the parsed jobs and reports the one picked', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(Response.json({ graph }))),
    )
    const onSelectJob = vi.fn()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <PipelineDesigner yaml="jobs: {}" onSelectJob={onSelectJob} />
      </QueryClientProvider>,
    )
    const job = await screen.findByRole('button', { name: /^deploy\./ })
    fireEvent.keyDown(job, { key: 'Enter' })
    expect(onSelectJob).toHaveBeenCalledWith('deploy')
    expect(job).toHaveAttribute('aria-pressed', 'true')
  })
})
