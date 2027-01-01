import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import {
  forgetViewedProject,
  rememberViewedProject,
} from '../lib/createProject'
import { CreateComposeFields } from './CreateComposeFields'
import { oversizedFile } from '../test/badFiles'

const list = vi.hoisted(() => {
  const state: { data: unknown; isPending: boolean } = {
    data: undefined,
    isPending: false,
  }
  return { state }
})
vi.mock('../queries/nodes', () => ({
  useNodeListOptional: () => list.state,
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (k: string, o?: { name?: string }) => `${k}:${o?.name ?? ''}`,
  }),
}))

const nodes = [
  { id: 'n1', name: 'alpha', accepts_app_workloads: true, schedulable: true },
  { id: 'n2', name: 'beta', accepts_app_workloads: true, schedulable: true },
]

function wrap(nodeParam?: string) {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <CreateComposeFields open onCreated={vi.fn()} nodeParam={nodeParam} />
    </QueryClientProvider>,
  )
}

function picker(): HTMLSelectElement {
  return document.getElementById('compose-node') as HTMLSelectElement
}

beforeEach(() => {
  list.state = { data: nodes, isPending: false }
})

describe('CreateComposeFields node link param', () => {
  it('preselects a valid node and shows the chip', () => {
    wrap('n1')
    expect(picker().value).toBe('n1')
    expect(screen.getByText('done.deployingTo:alpha')).toBeTruthy()
  })
  it('leaves the picker on auto for an invalid id', () => {
    wrap('ghost')
    expect(picker().value).toBe('')
    expect(screen.queryByText(/done.deployingTo/)).toBeNull()
  })
  it('holds submit while the node list loads', () => {
    list.state = { data: undefined, isPending: true }
    wrap('n1')
    const submit = document.querySelector('button[type="submit"]')
    expect((submit as HTMLButtonElement).disabled).toBe(true)
  })
})

describe('CreateComposeFields project', () => {
  it('deploys a new stack into the project being viewed', async () => {
    rememberViewedProject('prj_1')
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response('{}', { status: 404 })),
    )
    vi.stubGlobal('fetch', fetchMock)
    wrap()
    fireEvent.input(document.querySelector('input[name="name"]') as Element, {
      target: { value: 'demo' },
    })
    fireEvent.input(document.getElementById('compose-yaml') as Element, {
      target: { value: 'services:\n  web:\n    image: nginx\n' },
    })
    fireEvent.submit(document.querySelector('form') as Element)

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/apps/demo/compose?project_id=prj_1',
        expect.objectContaining({ method: 'POST' }),
      )
    })
    forgetViewedProject('prj_1')
    vi.unstubAllGlobals()
  })
})

describe('CreateComposeFields file upload', () => {
  it('refuses an oversized file and leaves the YAML alone', async () => {
    wrap()
    fireEvent.change(
      document.querySelector('input[type="file"]') as HTMLInputElement,
      { target: { files: [oversizedFile('big.yaml')] } },
    )
    expect(await screen.findByText('fileRead.tooLarge:big.yaml')).toBeTruthy()
    expect(
      (document.getElementById('compose-yaml') as HTMLTextAreaElement).value,
    ).toBe('')
  })
})
