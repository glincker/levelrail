import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import { ResultGrid } from './ResultGrid'
import databasesEn from '../../locales/en/databases.json'
import stripEn from '../../locales/en/dbExplorerStrip.json'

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

describe('ResultGrid', () => {
  it('reads as a table and renders duplicate column names without warnings', () => {
    const error = vi.spyOn(console, 'error')
    render(
      <I18nextProvider i18n={testI18n}>
        <ResultGrid columns={['id', 'id']} rows={[['1', '2']]} />
      </I18nextProvider>,
    )
    expect(
      screen.getByRole('table', { name: stripEn.results.tableLabel }),
    ).toHaveAttribute('aria-rowcount', '2')
    expect(screen.getAllByRole('columnheader')).toHaveLength(2)
    expect(error).not.toHaveBeenCalled()
    error.mockRestore()
  })
})
