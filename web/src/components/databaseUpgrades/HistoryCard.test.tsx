import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import databaseUpgrades from '../../locales/en/databaseUpgrades.json'
import type { UpgradeRun } from '../../types/databaseUpgrades'
import { HistoryCard } from './HistoryCard'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { databaseUpgrades } },
  defaultNS: 'databaseUpgrades',
})

function run(timings: Record<string, string>): UpgradeRun {
  return {
    id: 'dbu_1',
    database_name: 'main',
    engine: 'postgres',
    from_version: '16.9',
    to_version: '16.11',
    kind: 'patch',
    source: 'manual',
    state: 'upgrading',
    phase: 'snapshot',
    verify_after: true,
    revert_on_failure: true,
    timings,
    created_at: '2026-10-10T00:00:00Z',
  }
}

describe('HistoryCard active run', () => {
  it.each([
    ['says it waits while the server is away', '2026-10-10T03:00:00Z', 1],
    ['shows no wait otherwise', '', 0],
  ])('%s', (_name, since, count) => {
    const active = run(since ? { waiting_server: since } : {})
    render(
      <I18nextProvider i18n={i18n}>
        <HistoryCard active={active} history={[active]} />
      </I18nextProvider>,
    )
    expect(screen.queryAllByText(/Waiting for the server since/)).toHaveLength(
      count,
    )
  })
})
