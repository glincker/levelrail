import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import nodesEn from '../locales/en/nodes.json'
import type { NodeResource } from '../types/nodeDetail'
import { NodeNeverConnectedAlert } from './NodeNeverConnected'

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))
vi.mock('@/hooks/useBrand', () => ({
  useBrand: () => ({ ShortName: 'Acme' }),
}))
vi.mock('../queries/nodes', () => ({
  useDeleteNode: () => ({ isPending: false, isError: false }),
  nodeDetailQueryOptions: () => ({}),
}))
vi.mock('@tanstack/react-query', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-query')>()),
  useQuery: () => ({}),
}))
const token = vi.hoisted(() => ({ refused: false }))
vi.mock('../queries/nodeCert', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../queries/nodeCert')>()),
  useCreateNodeReenrollToken: () => ({
    mutate: (_id: string, opts: { onSuccess: (r: object) => void }) => {
      if (!token.refused) {
        opts.onSuccess({
          token: 'tok-1',
          expires_at: '2026-09-25T12:00:00Z',
          agent_binary: 'acme-agent',
        })
      }
    },
    reset: vi.fn(),
    isPending: false,
    isError: token.refused,
    error: new Error('forbidden'),
  }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['nodes'],
  defaultNS: 'nodes',
  resources: { en: { nodes: nodesEn } },
  interpolation: { escapeValue: false },
})

describe('NodeNeverConnectedAlert', () => {
  afterEach(cleanup)

  it('shows three checks and a log command, claiming nothing about the host', () => {
    render(
      <I18nextProvider i18n={testI18n}>
        <NodeNeverConnectedAlert
          node={
            {
              id: 'n1',
              status_reason: 'enrolled_never_connected',
            } as NodeResource
          }
        />
      </I18nextProvider>,
    )
    expect(
      screen.getAllByRole('listitem').map((li) => li.dataset.state),
    ).toEqual(['pass', 'fail', 'unchecked'])
    expect(document.body.textContent).toContain('journalctl -u acme-agent')
  })
})

const pending = {
  id: 'n1',
  name: 'web-1',
  status: 'pending',
  status_reason: 'enrolled_never_connected',
} as NodeResource

function ui(node: NodeResource) {
  return (
    <I18nextProvider i18n={testI18n}>
      <NodeNeverConnectedAlert node={node} />
    </I18nextProvider>
  )
}

async function generate() {
  fireEvent.click(
    await screen.findByRole('button', { name: 'New join command' }),
  )
  fireEvent.click(
    screen.getByRole('button', { name: 'Generate re-enroll token' }),
  )
}

describe('NodeNeverConnectedAlert new join command', () => {
  afterEach(() => {
    cleanup()
    token.refused = false
  })

  it('waits after issuing a command and says when the node connects', async () => {
    const view = render(ui(pending))
    await generate()
    expect(screen.getByText(/APP_REENROLL_TOKEN=tok-1/)).toBeTruthy()
    expect(document.body.textContent).toContain('Waiting for the agent')
    view.rerender(
      ui({
        id: 'n1',
        name: 'web-1',
        status: 'online',
        last_seen_at: '2026-09-25T12:00:00Z',
      } as NodeResource),
    )
    expect(document.body.textContent).toContain('web-1 is connected')
  })

  it('does not wait when the server refuses the token', async () => {
    token.refused = true
    render(ui(pending))
    await generate()
    expect(screen.getByText('forbidden')).toBeTruthy()
    expect(document.body.textContent).not.toContain('Waiting for the agent')
  })
})
