import { afterEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { FleetPage } from './FleetPage'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({
      children,
      params,
      className,
    }: {
      children?: ReactNode
      params?: { name: string }
      className?: string
    }) => (
      <a href={`/apps/${params?.name ?? ''}/overview`} className={className}>
        {children}
      </a>
    ),
  }
})

afterEach(() => vi.unstubAllGlobals())

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

describe('FleetPage', () => {
  it('lists findings with app links, then the start order', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          url.endsWith('/fleet-audit')
            ? json({
                host_ports: [
                  {
                    app: 'web',
                    host_port: 80,
                    container_port: 8080,
                    protocol: 'tcp',
                    conflict: true,
                  },
                ],
                no_memory_limit: ['api'],
                no_health_check: [],
                floating_image_tag: [],
                single_replica: [],
              })
            : json({ stages: [['database:pg'], ['app:web', 'app:api']] }),
        ),
      ),
    )
    renderWithQueryI18n(<FleetPage />)
    const link = await screen.findByRole('link', { name: 'web' })
    expect(link).toHaveAttribute('href', '/apps/web/overview')
    expect(screen.getByRole('link', { name: 'api' })).toBeInTheDocument()

    await userEvent
      .setup()
      .click(screen.getByRole('tab', { name: 'Start order' }))
    expect(await screen.findByText('pg')).toBeInTheDocument()
  })

  it('shows an error state', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json({ error: 'x' }, 500))),
    )
    renderWithQueryI18n(<FleetPage />)
    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })
})
