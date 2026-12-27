import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import statePlaceholders from '../../locales/en/statePlaceholders.json'
import { MeshPeersPanel } from './MeshPeersPanel'

const failure = vi.hoisted(() => ({
  error: null as Error | null,
  refetch: vi.fn(),
}))
vi.mock('../LoadError', () => ({
  LoadError: ({ onRetry }: { onRetry: () => void }) => (
    <button type="button" onClick={onRetry}>
      Retry
    </button>
  ),
}))
vi.mock('../../queries/mesh', () => ({
  useMeshStatus: () => ({
    isPending: false,
    error: failure.error,
    refetch: failure.refetch,
    data: failure.error
      ? undefined
      : {
          enabled: true,
          peers: [
            {
              node_id: 'n1',
              name: 'alpha',
              public_key: 'k1',
              mesh_address: '10.90.0.2',
              healthy: false,
              live: true,
            },
          ],
        },
  }),
}))
vi.mock('../DeleteNodeDialog', () => ({ DeleteNodeDialog: () => null }))
vi.mock('../RejoinMeshButton', () => ({ RejoinMeshButton: () => null }))
vi.mock('../RotateMeshKeyDialog', () => ({ RotateMeshKeyDialog: () => null }))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { statePlaceholders, common: {} } },
  interpolation: { escapeValue: false },
})

describe('MeshPeersPanel', () => {
  it('hints what to do for a stale peer and offers to copy its address', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <MeshPeersPanel />
      </I18nextProvider>,
    )
    expect(
      screen.getByText(statePlaceholders.mesh.staleHint),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Copy mesh address of alpha' }),
    ).toBeInTheDocument()
  })

  it('says the peers failed to load and retries', () => {
    failure.error = new Error('boom')
    render(
      <I18nextProvider i18n={i18n}>
        <MeshPeersPanel />
      </I18nextProvider>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(failure.refetch).toHaveBeenCalled()
    failure.error = null
  })
})
