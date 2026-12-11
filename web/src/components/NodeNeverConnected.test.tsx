import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import nodesEn from '../locales/en/nodes.json'
import type { NodeResource } from '../types/nodeDetail'
import { NodeNeverConnectedAlert } from './NodeNeverConnected'

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))
vi.mock('@/hooks/useBrand', () => ({
  useBrand: () => ({ ShortName: 'Acme' }),
}))
vi.mock('../queries/nodes', () => ({
  useDeleteNode: () => ({ isPending: false, isError: false }),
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
