import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import policiesEn from '../../locales/en/deployPolicies.json'
import { PolicyCheckResults } from './PolicyCheckResults'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['deployPolicies'],
  defaultNS: 'deployPolicies',
  resources: { en: { deployPolicies: policiesEn } },
  interpolation: { escapeValue: false },
})

afterEach(cleanup)

describe('PolicyCheckResults', () => {
  it('says which past deploys would have been flagged', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <PolicyCheckResults
          result={{
            checked: 1,
            failing: 0,
            warning: 0,
            apps: [],
            history: {
              days: 30,
              deploys: 5,
              flagged: 2,
              apps: [
                {
                  app: 'web',
                  flagged: 2,
                  codes: ['policy_latest_tag_forbidden'],
                },
              ],
            },
          }}
        />
      </I18nextProvider>,
    )
    expect(screen.getByText(/2 of 5 deploys/)).toBeDefined()
    expect(screen.getByText(/web: 2/)).toBeDefined()
  })
})
