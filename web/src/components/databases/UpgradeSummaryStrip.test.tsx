import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import databaseUpgrades from '../../locales/en/databaseUpgrades.json'
import { UpgradeSummaryStrip } from './UpgradeSummaryStrip'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    params,
  }: {
    children: ReactNode
    params: { name: string }
  }) => <a href={`/databases/${params.name}/settings`}>{children}</a>,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { databaseUpgrades } },
  defaultNS: 'databaseUpgrades',
  interpolation: { escapeValue: false },
})

afterEach(() => {
  vi.unstubAllGlobals()
})

const item = (database: string, extra = {}) => ({
  database,
  engine: 'postgres',
  version: '16.1',
  support: 'supported',
  security: false,
  available: 1,
  ...extra,
})

it('lists waiting databases with security fixes first and leaves out the rest', async () => {
  const items = [
    item('a'),
    item('b'),
    item('c'),
    item('d'),
    item('z', { security: true }),
    item('running', { active_state: 'upgrading' }),
    item('current', { available: 0 }),
  ]
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(Response.json({ items }))),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <UpgradeSummaryStrip />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  expect(
    await screen.findByText('5 databases have an upgrade waiting'),
  ).toBeInTheDocument()
  const links = () =>
    screen.getAllByRole('link').map((l) => l.getAttribute('href'))
  expect(links()[0]).toBe('/databases/z/settings')
  expect(links()).toHaveLength(4)
  await userEvent.click(screen.getByRole('button', { name: 'Show 1 more' }))
  expect(links()).toHaveLength(5)
  expect(screen.queryByText('running')).toBeNull()
})
