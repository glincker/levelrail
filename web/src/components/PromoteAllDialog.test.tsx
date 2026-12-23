import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import deploysEn from '../locales/en/deploys.json'
import { PromoteAllRow } from './PromoteAllDialog'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['deploys'],
  defaultNS: 'deploys',
  resources: { en: { deploys: deploysEn } },
  interpolation: { escapeValue: false },
})

const plan = {
  source_app: 'web',
  target_app: 'web-prod',
  from_image: 'a:1',
  to_image: 'a:2',
  status: 'ready',
}

describe('PromoteAllRow', () => {
  it('shows env contract warning keys only when present', () => {
    const { rerender } = render(
      <I18nextProvider i18n={testI18n}>
        <ul>
          <PromoteAllRow plan={plan} />
        </ul>
      </I18nextProvider>,
    )
    expect(screen.queryByText(/contract warning/i)).toBeNull()
    rerender(
      <I18nextProvider i18n={testI18n}>
        <ul>
          <PromoteAllRow plan={{ ...plan, warnings: ['KEY_A', 'KEY_B'] }} />
        </ul>
      </I18nextProvider>,
    )
    expect(screen.getByText(/KEY_A, KEY_B/)).toBeTruthy()
  })
})
