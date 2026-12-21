import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { TemplateDeployForm } from './TemplateDeployForm'
import type { TemplateManifest } from '../../types/compose'

const list = vi.hoisted(() => {
  const state: { data: unknown; isPending: boolean } = {
    data: undefined,
    isPending: false,
  }
  return { state }
})
vi.mock('../../queries/nodes', () => ({
  useNodeListOptional: () => list.state,
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
  useNavigate: () => vi.fn(),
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
const manifest: TemplateManifest = {
  id: 'wikijs',
  name: 'Wiki.js',
  description: 'A wiki.',
  category: 'Productivity',
  documentation_url: 'https://example.com',
  env: [],
}

function wrap(nodeParam?: string) {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <TemplateDeployForm manifest={manifest} nodeParam={nodeParam} />
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  window.localStorage.clear()
  list.state = { data: nodes, isPending: false }
})

describe('TemplateDeployForm node link param', () => {
  it('preselects a valid node and shows the chip', () => {
    wrap('n2')
    expect(screen.getByRole<HTMLSelectElement>('combobox').value).toBe('n2')
    expect(screen.getByText('done.deployingTo:beta')).toBeTruthy()
  })
  it('leaves the picker on auto for an invalid id', () => {
    wrap('ghost')
    expect(screen.getByRole<HTMLSelectElement>('combobox').value).toBe('')
    expect(screen.queryByText(/done.deployingTo/)).toBeNull()
  })
  it('holds Deploy while the node list loads', () => {
    list.state = { data: undefined, isPending: true }
    wrap('n1')
    const deploy = screen.getByRole('button', { name: /form.deploy/ })
    expect((deploy as HTMLButtonElement).disabled).toBe(true)
  })
})
