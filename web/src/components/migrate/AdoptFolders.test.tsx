import type { ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { AdoptFolders } from './AdoptFolders'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    to,
    params,
    ...rest
  }: {
    children?: ReactNode
    to: string
    params: { name: string }
  }) => (
    <a {...rest} href={to.replace('$name', params.name)}>
      {children}
    </a>
  ),
}))

const scan = {
  root: '/srv/stacks',
  truncated: false,
  projects: [
    {
      name: 'shop',
      app_name: 'shop',
      path: '/srv/stacks/shop',
      compose_file: 'compose.yaml',
      services: [{ name: 'web', image: 'nginx:1.27' }],
      volumes: [],
      env: [],
      warnings: [],
      blockers: [],
      running: false,
    },
  ],
}

describe('AdoptFolders', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('offers a button to open the created app after moving in', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(
              url.includes('/apply')
                ? { app: 'shop', services: ['shop-web'], volumes: [] }
                : scan,
            ),
          ),
        ),
      ),
    )
    const user = userEvent.setup()
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <AdoptFolders />
        </QueryClientProvider>
      </AllI18n>,
    )
    await user.type(screen.getByRole('textbox'), '/srv/stacks')
    await user.click(screen.getByRole('button', { name: 'Find projects' }))
    await user.click(await screen.findByRole('checkbox'))
    await user.click(screen.getByRole('button', { name: 'Move in' }))
    expect(
      await screen.findByRole('link', { name: 'Open shop-web' }),
    ).toHaveAttribute('href', '/apps/shop-web')
  })

  it('shows env names without opening anything', async () => {
    const withEnv = {
      ...scan,
      projects: [
        { ...scan.projects[0], env: [{ name: 'API_TOKEN', secret: false }] },
      ],
    }
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify(withEnv)))),
    )
    const user = userEvent.setup()
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <AdoptFolders />
        </QueryClientProvider>
      </AllI18n>,
    )
    await user.type(screen.getByRole('textbox'), '/srv/stacks')
    await user.click(screen.getByRole('button', { name: 'Find projects' }))
    expect(await screen.findByText('API_TOKEN')).toBeVisible()
  })
})
