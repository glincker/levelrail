import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import { RedisKeyBrowser } from './RedisKeyBrowser'
import databasesEn from '../../locales/en/databases.json'
import stripEn from '../../locales/en/dbExplorerStrip.json'

vi.mock('../../hooks/useMediaQuery', () => ({ useMediaQuery: () => true }))
vi.mock('../../queries/databaseViewer', () => ({
  useRedisKeys: () => ({
    data: { pages: [{ keys: [{ key: 'session:1', type: 'string' }] }] },
    isLoading: false,
    error: null,
    hasNextPage: false,
  }),
  useRedisKey: () => ({ data: undefined, isLoading: true, error: null }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['databases', 'dbExplorerStrip'],
  defaultNS: 'databases',
  resources: {
    en: { databases: databasesEn, dbExplorerStrip: stripEn },
  },
  interpolation: { escapeValue: false },
})

describe('RedisKeyBrowser on a narrow screen', () => {
  it('folds the list after a pick and focuses the key heading', async () => {
    const user = userEvent.setup()
    render(
      <I18nextProvider i18n={testI18n}>
        <RedisKeyBrowser databaseName="cache" />
      </I18nextProvider>,
    )
    await user.click(screen.getByRole('button', { name: /session:1/ }))
    expect(screen.getByRole('heading', { name: 'session:1' })).toHaveFocus()
    expect(
      screen.getByRole('button', { name: stripEn.picker.change }),
    ).toBeInTheDocument()
  })
})
