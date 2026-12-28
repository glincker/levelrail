import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import liftNodeEn from '../../locales/en/liftNode.json'
import nodePluginsEn from '../../locales/en/nodePlugins.json'
import { AddNodeDone } from './AddNodeDone'
import { MapReturnContext } from './mapReturn'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['nodePlugins', 'liftNode'],
  defaultNS: 'nodePlugins',
  resources: { en: { nodePlugins: nodePluginsEn, liftNode: liftNodeEn } },
  interpolation: { escapeValue: false },
})

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    to,
    params,
    search,
    children,
    ...rest
  }: {
    to: string
    params?: { id: string }
    search?: { node: string }
    children: React.ReactNode
  }) => (
    <a href={to} data-id={params?.id} data-node={search?.node} {...rest}>
      {children}
    </a>
  ),
}))

let allowed = true
vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => allowed }),
}))

let preflight: { pass: number; warn: number; fail: number } | undefined
vi.mock('../../queries/nodeOnboarding', () => ({
  useNodeOnboarding: () => ({
    data: preflight ? { reported: true, summary: preflight } : undefined,
  }),
}))

let nodes: { id: string; name: string; status: string }[] = []
vi.mock('../../queries/nodes', () => ({
  useNodeListOptional: () => ({ data: nodes }),
}))

afterEach(() => {
  cleanup()
  allowed = true
  nodes = []
  preflight = undefined
})

describe('AddNodeDone', () => {
  // Cloud and SSH pass the node id, token and manual enrol pass the chosen name.
  it.each([
    ['cloud and SSH by id', { nodeId: 'n1' }],
    ['token and manual by name', { nodeName: 'edge-1' }],
  ])('links deploy to the node when online (%s)', (_label, props) => {
    nodes = [{ id: 'n1', name: 'edge-1', status: 'online' }]
    render(<AddNodeDone {...props} onClose={() => undefined} />)
    expect(screen.getByRole('status').textContent).toBe('Online')
    const deploy = screen.getByRole('link', { name: 'Deploy to this server' })
    expect(deploy.getAttribute('href')).toBe('/apps/new')
    expect(deploy.getAttribute('data-node')).toBe('n1')
    expect(
      screen.getByRole('link', { name: 'Open server' }).getAttribute('data-id'),
    ).toBe('n1')
  })

  it('does not wait on a server it cannot identify', () => {
    render(<AddNodeDone onClose={() => undefined} />)
    expect(screen.queryByRole('status')).toBeNull()
    expect(screen.queryByText('Deploy to this server')).toBeNull()
  })

  it('hides deploy without the deploy ability', () => {
    allowed = false
    nodes = [{ id: 'n1', name: 'edge-1', status: 'online' }]
    render(<AddNodeDone nodeId="n1" onClose={() => undefined} />)
    expect(screen.queryByText('Deploy to this server')).toBeNull()
    expect(screen.getByRole('link', { name: 'Open server' })).toBeTruthy()
  })

  it('shows connecting and a disabled deploy with a reason while not online', () => {
    nodes = [{ id: 'n1', name: 'edge-1', status: 'pending' }]
    render(<AddNodeDone nodeId="n1" onClose={() => undefined} />)
    expect(screen.getByRole('status').textContent).toBe('Connecting')
    const deploy = screen.getByRole('button', { name: 'Deploy to this server' })
    expect(deploy.hasAttribute('disabled')).toBe(true)
    expect(screen.getByText('Available once it is online.')).toBeTruthy()
  })
})

describe('AddNodeDone preflight', () => {
  it('summarizes checks and offers the next steps', () => {
    nodes = [{ id: 'n1', name: 'edge-1', status: 'online' }]
    preflight = { pass: 4, warn: 1, fail: 2 }
    render(<AddNodeDone nodeId="n1" onClose={() => undefined} />)
    expect(
      screen.getByText('Preflight: 4 passed, 1 warnings, 2 failed'),
    ).toBeTruthy()
    expect(
      screen
        .getByRole('link', { name: 'Fix problems' })
        .getAttribute('data-id'),
    ).toBe('n1')
    expect(screen.getByRole('link', { name: 'Move an app here' })).toBeTruthy()
  })
})

describe('AddNodeDone from a map', () => {
  it('reports the arriving server and offers the way back', () => {
    nodes = [{ id: 'n1', name: 'edge-1', status: 'online' }]
    const arrive = vi.fn()
    const leave = vi.fn()
    const onClose = vi.fn()
    render(
      <MapReturnContext value={{ arrive, leave }}>
        <AddNodeDone nodeName="edge-1" onClose={onClose} />
      </MapReturnContext>,
    )
    expect(arrive).toHaveBeenLastCalledWith('n1')
    fireEvent.click(screen.getByRole('button', { name: 'Back to map' }))
    expect(onClose).toHaveBeenCalledOnce()
    expect(leave).not.toHaveBeenCalled()
  })
})
