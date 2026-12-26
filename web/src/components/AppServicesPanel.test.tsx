import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { AppServicesPanel } from './AppServicesPanel'
import { AllI18n } from '../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { appGroupKeys } from '../queries/appGroup'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    to,
    params,
    'aria-label': label,
  }: {
    children: React.ReactNode
    to: string
    params: { name: string }
    'aria-label'?: string
  }) => (
    <a href={to.replace('$name', params.name)} aria-label={label}>
      {children}
    </a>
  ),
}))

vi.mock('./ServiceActions', () => ({ ServiceActions: () => null }))

describe('AppServicesPanel', () => {
  it('links each service of a group to its own logs', () => {
    const client = createTestQueryClient()
    client.setQueryData(appGroupKeys.detail('shop'), {
      app_id: 'shop',
      status: { label: 'Attention needed', variant: 'destructive' },
      services: [
        { name: 'shop', image: 'a', port: 80 },
        { name: 'shop-worker', image: 'b', port: 81 },
      ],
    })
    render(
      <AllI18n>
        <QueryClientProvider client={client}>
          <AppServicesPanel appName="shop" />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(
      screen.getAllByRole('link', { name: 'Logs for shop-worker' })[0],
    ).toHaveAttribute('href', '/apps/shop-worker/logs')
  })
})
