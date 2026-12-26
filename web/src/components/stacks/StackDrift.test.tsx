import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import stacksEn from '../../locales/en/stacks.json'
import { DriftSummary } from './StackDrift'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['stacks'],
  defaultNS: 'stacks',
  resources: { en: { stacks: stacksEn } },
  interpolation: { escapeValue: false },
})

describe('DriftSummary', () => {
  it('lists the drifted items and the next step without a click', () => {
    const { container } = render(
      <I18nextProvider i18n={testI18n}>
        <DriftSummary
          drift={{
            status: 'drifted',
            summary: [{ kind: 'app', name: 'web', action: 'changed' }],
          }}
        />
      </I18nextProvider>,
    )
    expect(screen.getByText('app/web')).toBeTruthy()
    expect(screen.getByText(/^Next:/)).toBeTruthy()
    expect(container.querySelector('details')).toBeNull()
  })
})
