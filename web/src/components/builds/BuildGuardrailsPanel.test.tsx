import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { BuildGuardrailNode } from '../../queries/buildPerformance'
import { renderInRouter } from '../../test/renderInRouter'
import { BuildGuardrailsPanel } from './BuildGuardrailsPanel'
import { guardrailChanges } from './buildGuardrailFix'

let root = true
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => root }))

function node(over: Partial<BuildGuardrailNode>): BuildGuardrailNode {
  return {
    id: 'a',
    name: 'alpha',
    known: true,
    level: 'danger',
    enforcement: 'available',
    capacity: { cpus: 8, pool_mb: 8000 },
    envelope: {
      max_concurrent: 2,
      memory_mb: 4000,
      cpu_millis: 3000,
      timeout_seconds: 1800,
      exhausted: false,
    },
    ceilings: {
      max_concurrent: 8,
      memory_total_mb: 15000,
      timeout_seconds: 7200,
    },
    effective: {
      max_concurrent: 2,
      memory_mb: 0,
      cpu_millis: 2000,
      timeout_seconds: 1800,
    },
    findings: [
      { field: 'memory_mb', level: 'danger', message: 'memory has no limit' },
      { field: 'cpu_millis', level: 'custom', message: 'changed by hand' },
    ],
    ...over,
  }
}

const envelope = node({}).envelope
const small = node({
  id: 'b',
  name: 'beta',
  envelope: { ...envelope, memory_mb: 1500 },
})
const unknown = node({
  id: 'c',
  name: 'gamma',
  known: false,
  envelope: { ...envelope, memory_mb: 0 },
})
const full = node({
  id: 'd',
  name: 'delta',
  envelope: { ...envelope, memory_mb: 100, exhausted: true },
})

let nodes: BuildGuardrailNode[]
let readStatus: number
let saveStatus: number
const puts: string[] = []
const onFixed = vi.fn()

function reply(status: number, body: unknown) {
  return Promise.resolve(new Response(JSON.stringify(body), { status }))
}

const show = () =>
  renderInRouter(<BuildGuardrailsPanel overrides={{}} onFixed={onFixed} />)

describe('BuildGuardrailsPanel', () => {
  beforeEach(() => {
    root = true
    nodes = [node({}), small]
    readStatus = 200
    saveStatus = 200
    puts.length = 0
    onFixed.mockClear()
    vi.stubGlobal('fetch', (url: string, init?: RequestInit) => {
      if (url === '/api/v1/build-limits' && init?.method === 'PUT') {
        puts.push(init.body as string)
        return reply(saveStatus, { error: 'could not save' })
      }
      if (url === '/api/v1/build-guardrails') {
        return reply(readStatus, { level: 'danger', nodes })
      }
      return reply(404, { error: 'not found' })
    })
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('previews, then saves only the unsafe field at the lowest safe value', async () => {
    await show()
    fireEvent.click(
      await screen.findByRole('button', { name: 'Use safe limits' }),
    )
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText('No limit')).toBeInTheDocument()
    expect(within(dialog).getByText('1500 MB')).toBeInTheDocument()
    expect(within(dialog).getByText('beta')).toBeInTheDocument()
    expect(puts).toEqual([])
    fireEvent.click(
      within(dialog).getByRole('button', { name: 'Save safe limits' }),
    )
    await waitFor(() => {
      expect(onFixed).toHaveBeenCalledOnce()
    })
    expect(puts).toEqual([JSON.stringify({ memory_mb: 1500 })])
  })

  it('keeps the dialog open when saving fails', async () => {
    saveStatus = 500
    await show()
    fireEvent.click(
      await screen.findByRole('button', { name: 'Use safe limits' }),
    )
    fireEvent.click(
      await screen.findByRole('button', { name: 'Save safe limits' }),
    )
    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    expect(onFixed).not.toHaveBeenCalled()
  })

  it('shows findings but no button to a reader without root', async () => {
    root = false
    await show()
    expect(await screen.findAllByText('memory has no limit')).toHaveLength(2)
    expect(screen.queryByRole('button', { name: 'Use safe limits' })).toBeNull()
  })

  it('shows an error when the read fails', async () => {
    readStatus = 500
    await show()
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Could not check the limits',
    )
  })

  it('links to the servers when there is no room, and says caps are off', async () => {
    nodes = [{ ...full, enforcement: 'not_enforced' }]
    await show()
    expect(
      await screen.findByRole('link', { name: 'Open servers' }),
    ).toHaveAttribute('href', '/nodes')
    expect(screen.getByText(/cannot apply CPU and memory caps/)).toBeVisible()
    expect(screen.queryByRole('button', { name: 'Use safe limits' })).toBeNull()
  })
})

describe('guardrailChanges', () => {
  it('ignores servers of unknown size and servers without room', () => {
    expect(guardrailChanges([unknown, full])).toEqual([])
    expect(guardrailChanges([node({}), unknown, full])).toEqual([
      { field: 'memory_mb', from: 0, to: 4000, server: 'alpha' },
    ])
  })

  it('never raises a limit that is already lower', () => {
    const low = node({ effective: { ...small.effective, memory_mb: 1000 } })
    expect(guardrailChanges([low])).toEqual([])
  })
})
