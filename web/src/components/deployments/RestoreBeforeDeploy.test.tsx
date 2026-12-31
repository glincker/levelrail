import { screen } from '@testing-library/react'
import { QueryClient } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../../test/renderInRouter'
import type { AppDetail } from '../../types/appDetail'
import { RestoreBeforeDeploy } from './RestoreBeforeDeploy'

const app = {
  name: 'web',
  database_attachment: { database_name: 'main' },
} as unknown as AppDetail

function stub(engine: string, enabled: boolean, hasBase = true) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () =>
          Promise.resolve(
            String(url).endsWith('/pitr')
              ? { enabled, has_base_backup: hasBase }
              : { name: 'main', engine },
          ),
      } as unknown as Response),
    ),
  )
}

const show = (status?: string) =>
  renderInRouter(
    <RestoreBeforeDeploy
      app={app}
      startedAt="2026-12-01T10:00:00Z"
      status={status}
    />,
    new QueryClient({ defaultOptions: { queries: { retry: false } } }),
  )

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RestoreBeforeDeploy', () => {
  it('links a Postgres database with restore on, at the deploy start', async () => {
    stub('postgres', true)
    await show()
    const link = await screen.findByRole('link', {
      name: 'Restore main to before this deploy',
    })
    expect(link.getAttribute('href')).toContain('restore_at=')
    expect(link.getAttribute('href')).toContain('#point-in-time')
  })

  it('offers nothing without a base backup', async () => {
    stub('postgres', true, false)
    await show()
    expect(screen.queryByRole('link')).toBeNull()
  })

  it('offers nothing on a refused deploy', async () => {
    stub('postgres', true)
    await show('refused')
    expect(screen.queryByRole('link')).toBeNull()
  })

  it('offers nothing when restore is off', async () => {
    stub('postgres', false)
    await show()
    expect(screen.queryByRole('link')).toBeNull()
  })
})
