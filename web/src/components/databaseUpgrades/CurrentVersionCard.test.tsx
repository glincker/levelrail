import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import databaseUpgrades from '../../locales/en/databaseUpgrades.json'
import type { DatabaseUpgrades } from '../../types/databaseUpgrades'
import { CurrentVersionCard } from './CurrentVersionCard'

vi.mock('../../queries/databases', () => ({
  useDatabase: () => ({
    data: { name: 'main', engine: 'postgres', node_id: 'n2' },
  }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({
    to,
    params,
    children,
  }: {
    to: string
    params: { id: string }
    children: ReactNode
  }) => <a href={to.replace('$id', params.id)}>{children}</a>,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { databaseUpgrades } },
  defaultNS: 'databaseUpgrades',
})

function data(blockers: string[]): DatabaseUpgrades {
  return {
    advice: {
      engine: 'postgres',
      current: '16.1',
      support: 'supported',
      catalog_updated: '2026-01-01',
    },
    blockers,
  } as unknown as DatabaseUpgrades
}

describe('CurrentVersionCard backup call to action', () => {
  it('turns the missing backup target blocker into a setup button', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <CurrentVersionCard
          databaseName="main"
          data={data([
            'no saved backup target: every upgrade starts from a fresh backup, so none can run',
          ])}
        />
      </I18nextProvider>,
    )
    expect(
      screen.getByRole('button', { name: 'Set up backup storage' }),
    ).toBeInTheDocument()
    expect(screen.queryByText('Upgrades are blocked')).toBeNull()
  })

  it('links to the server when it is not connected', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <CurrentVersionCard
          databaseName="main"
          data={data([
            'server not connected: this database runs on edge-1, and an upgrade needs a live connection to it',
          ])}
        />
      </I18nextProvider>,
    )
    expect(screen.getByRole('link', { name: 'Open server' })).toHaveAttribute(
      'href',
      '/nodes/n2',
    )
    expect(screen.queryByText('Upgrades are blocked')).toBeNull()
  })
})
