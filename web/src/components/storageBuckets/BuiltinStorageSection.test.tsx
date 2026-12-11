import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NewSurfacesProviders } from '../../test/NewSurfacesProviders'
import { jsonResponse, newSurfacesI18n } from '../../test/newSurfacesI18n'
import { BuiltinStorageSection } from './BuiltinStorageSection'

vi.mock('@/components/ui/toast', () => ({ toast: { add: vi.fn() } }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => true, role: 'admin' }),
}))

const t = newSurfacesI18n.getFixedT('en', 'storageBuckets')

const bucket = {
  id: 'b1',
  name: 'files',
  target_id: 't1',
  prefix: 'b1/',
  public: false,
  quota_bytes: 0,
  lifecycle_days: 0,
  created_at: '2026-12-01T00:00:00Z',
  apps: [],
  builtin: true,
  state: 'ready',
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('BuiltinStorageSection', () => {
  it('shows the gateway reason and offers a purge after a not empty refusal', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (url.includes('/settings/object-storage')) {
          return Promise.resolve(
            jsonResponse({
              enabled: true,
              status: 'error',
              message: 'disk full',
            }),
          )
        }
        if (init?.method === 'DELETE') {
          return Promise.resolve(
            jsonResponse({ error: 'bucket is not empty' }, 409),
          )
        }
        return Promise.resolve(
          jsonResponse(url.includes('/storage/buckets') ? [bucket] : []),
        )
      }),
    )
    render(
      <NewSurfacesProviders>
        <BuiltinStorageSection />
      </NewSurfacesProviders>,
    )
    expect(await screen.findByText('disk full')).toBeInTheDocument()
    expect(screen.getByText(t('builtin.localOnly'))).toBeInTheDocument()
    await userEvent.click(
      await screen.findByRole('button', {
        name: t('builtin.deleteName', { name: 'files' }),
      }),
    )
    await userEvent.click(
      await screen.findByRole('button', { name: t('builtin.delete') }),
    )
    expect(await screen.findByText(t('builtin.notEmpty'))).toBeInTheDocument()
    expect(screen.getByText(t('builtin.purge'))).toBeInTheDocument()
  })
})
