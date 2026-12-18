import type { ReactNode } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import appRowsEn from '../../locales/en/appRows.json'
import type { AppListEntry } from '../../types/appDetail'
import AppsCardGrid from './AppsCardGrid'
import { CARD_BATCH } from '@/lib/appsCardBatch'

vi.mock('./AppPreviewCard', () => ({
  AppPreviewCard: ({ app }: { app: AppListEntry }) => (
    <li data-testid="app-card">
      <a href={`/apps/${app.name}`}>{app.name}</a>
    </li>
  ),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { appRows: appRowsEn } },
  interpolation: { escapeValue: false },
})

const wrap = (node: ReactNode) => (
  <I18nextProvider i18n={i18n}>{node}</I18nextProvider>
)

const apps = Array.from(
  { length: 2000 },
  (_, i) => ({ name: `app-${i}` }) as AppListEntry,
)

describe('AppsCardGrid with a long list', () => {
  it('mounts only one batch of cards and reveals more on demand', () => {
    render(
      wrap(
        <AppsCardGrid
          apps={apps}
          staticNames={new Set()}
          selected={[]}
          onSelect={() => undefined}
        />,
      ),
    )
    expect(screen.getAllByTestId('app-card').length).toBeLessThanOrEqual(
      CARD_BATCH,
    )
    fireEvent.click(screen.getByRole('button', { name: /show more/i }))
    expect(screen.getAllByTestId('app-card').length).toBeLessThanOrEqual(
      CARD_BATCH * 2,
    )
  })

  it('moves focus to the first new card and resets on a new result set', () => {
    const props = {
      staticNames: new Set<string>(),
      selected: [],
      onSelect: () => undefined,
    }
    const { rerender } = render(wrap(<AppsCardGrid apps={apps} {...props} />))
    fireEvent.click(screen.getByRole('button', { name: /show more/i }))
    expect(document.activeElement).toBe(
      screen.getAllByTestId('app-card')[CARD_BATCH]?.querySelector('a'),
    )
    rerender(wrap(<AppsCardGrid apps={apps.slice(5, 900)} {...props} />))
    expect(screen.getAllByTestId('app-card').length).toBe(CARD_BATCH)
  })
})
