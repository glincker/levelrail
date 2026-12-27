import { fireEvent, screen } from '@testing-library/react'
import i18next from 'i18next'
import { describe, expect, it, vi } from 'vitest'
import type { AttentionItem } from '@/lib/attention'
import { renderWithQuery } from '@/test/renderWithQuery'
import en from '../../../locales/en/fixServers.json'
import { ItemFixAction } from './ItemFixAction'
import '@/i18n'

const renew = vi.hoisted(() => vi.fn())
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => true }),
}))
vi.mock('@/queries/nodes', () => ({
  useNodeListOptional: () => ({
    data: [
      { id: 'n1', name: 'edge', cert: { state: 'critical' } },
      { id: 'n2', name: 'old', cert: { state: 'expired' } },
    ],
  }),
}))
vi.mock('@/queries/nodeTrust', () => ({
  useRenewNodeCert: () => ({
    mutate: renew,
    error: null,
    isPending: false,
    isSuccess: false,
  }),
}))
vi.mock('@/components/nodes/WakeButton', () => ({
  WakeButton: ({ node }: { node: { name: string } }) => (
    <button type="button">wake {node.name}</button>
  ),
}))
vi.mock('@/queries/certificates', () => ({
  certificatesQueryOptions: () => ({
    queryKey: ['certs'],
    queryFn: () => Promise.resolve([{ domain: 'a.io', apps: ['web'] }]),
  }),
}))
vi.mock('@/components/RenewCertificateButton', () => ({
  RenewCertificateButton: ({ appName }: { appName: string }) => (
    <button type="button">renew {appName}</button>
  ),
}))

i18next.addResourceBundle('en', 'fixServers', en)

const row = (id: string, target: AttentionItem['target']): AttentionItem => ({
  id,
  severity: 'warning',
  title: '',
  detail: '',
  target,
})

describe('server and certificate fixes on Status', () => {
  it('wakes an offline server', () => {
    renderWithQuery(
      <ItemFixAction item={row('node:n1', { kind: 'node', id: 'n1' })} />,
    )
    expect(screen.getByRole('button', { name: 'wake edge' })).toBeTruthy()
  })

  it('retries a failing agent certificate renewal', async () => {
    renderWithQuery(
      <ItemFixAction item={row('node-cert:n1', { kind: 'node', id: 'n1' })} />,
    )
    fireEvent.click(await screen.findByRole('button', { name: /edge/ }))
    expect(renew).toHaveBeenCalledWith('n1')
  })

  it('offers no retry for an expired agent certificate', () => {
    renderWithQuery(
      <ItemFixAction item={row('node-cert:n2', { kind: 'node', id: 'n2' })} />,
    )
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('renews a domain certificate through its app', async () => {
    renderWithQuery(
      <ItemFixAction
        item={row('cert:a.io', { kind: 'domain', name: 'a.io' })}
      />,
    )
    expect(
      await screen.findByRole('button', { name: 'renew web' }),
    ).toBeTruthy()
  })
})
