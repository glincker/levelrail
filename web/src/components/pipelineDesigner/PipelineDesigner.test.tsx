import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { useState } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { jobLine, layoutDesign } from '../../lib/pipelineDesign'
import type { PipelineDefinitionGraphData } from '../../types/pipelines'
import JobPanel from './JobPanel'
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

function renderEditable(edit: () => Response) {
  const sent: unknown[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (url.endsWith('/pipelines/edit')) {
        sent.push(JSON.parse(init?.body as string))
        return Promise.resolve(edit())
      }
      if (url.startsWith('/api/v1/nodes')) {
        return Promise.resolve(Response.json([]))
      }
      return Promise.resolve(Response.json({ graph }))
    }),
  )
  const onChange = vi.fn()
  function Harness() {
    const [yaml, setYaml] = useState('jobs: {}')
    return (
      <PipelineDesigner
        yaml={yaml}
        onChange={(next) => {
          onChange(next)
          setYaml(next)
        }}
      />
    )
  }
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Harness />
    </QueryClientProvider>,
  )
  return { sent, onChange }
}

async function openJob(name: RegExp) {
  fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
  const job = await screen.findByRole('button', { name })
  fireEvent.keyDown(job, { key: 'Enter' })
  return job
}

describe('pipeline designer editing', () => {
  it('adds a dependency through the edit endpoint and hands back the YAML', async () => {
    const { sent, onChange } = renderEditable(() =>
      Response.json({ yaml: 'edited', graph, diagnostics: [] }),
    )
    await openJob(/^deploy\./)
    fireEvent.change(screen.getByRole('combobox', { name: 'Add need' }), {
      target: { value: 'compile' },
    })
    await waitFor(() => expect(onChange).toHaveBeenCalledWith('edited'))
    expect(sent).toEqual([
      {
        yaml: 'jobs: {}',
        ops: [{ op: 'add_need', job: 'deploy', need: 'compile' }],
      },
    ])
    expect(screen.getByRole('button', { name: '1 change' })).toBeInTheDocument()
  })

  it('places a job with services on a server or by labels', () => {
    const onOp = vi.fn()
    render(
      <JobPanel
        node={{ ...graph.nodes[0]!, services: ['postgres'] }}
        jobs={['compile']}
        stages={[]}
        pending={false}
        servers={[{ id: 'n1', name: 'build-1' }]}
        onOp={onOp}
        onRename={vi.fn()}
        onRemove={vi.fn()}
        onClose={vi.fn()}
      />,
    )
    expect(screen.getByText(/postgres/)).toBeInTheDocument()
    const select = screen.getByRole('combobox', { name: 'Runs on' })
    fireEvent.change(select, { target: { value: 'server:n1' } })
    expect(onOp).toHaveBeenLastCalledWith({
      op: 'set_placement',
      job: 'compile',
      node: 'n1',
    })
    fireEvent.change(select, { target: { value: 'labels' } })
    fireEvent.change(screen.getByLabelText('Node labels'), {
      target: { value: 'gpu, arch=arm64' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Set labels' }))
    expect(onOp).toHaveBeenLastCalledWith({
      op: 'set_placement',
      job: 'compile',
      runs_on: ['gpu', 'arch=arm64'],
    })
  })

  it('adds a release step with its tag', () => {
    const onOp = vi.fn()
    render(
      <JobPanel
        node={graph.nodes[1]!}
        jobs={['compile', 'deploy']}
        stages={[]}
        pending={false}
        onOp={onOp}
        onRename={vi.fn()}
        onRemove={vi.fn()}
        onClose={vi.fn()}
      />,
    )
    fireEvent.change(screen.getByLabelText('Step type'), {
      target: { value: 'release' },
    })
    fireEvent.change(screen.getByLabelText('Tag (optional)'), {
      target: { value: 'v1.2.0' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Add step' }))
    expect(onOp).toHaveBeenCalledWith({
      op: 'add_step',
      job: 'deploy',
      uses: 'release',
      with: { tag: 'v1.2.0' },
    })
  })

  it('confirms a delete and shows why the server rejected it', async () => {
    const { sent, onChange } = renderEditable(() =>
      Response.json({ error: 'needs at least one job' }, { status: 400 }),
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    const job = await screen.findByRole('button', { name: /^compile\./ })
    fireEvent.keyDown(job, { key: 'Delete' })
    expect(sent).toEqual([])
    fireEvent.click(await screen.findByRole('button', { name: 'Remove job' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'needs at least one job',
    )
    expect(onChange).not.toHaveBeenCalled()
  })
})
