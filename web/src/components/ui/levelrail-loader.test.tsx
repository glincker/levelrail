import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import { LevelrailLoader } from './levelrail-loader'
import commonEn from '../../locales/en/common.json'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['common'],
  defaultNS: 'common',
  resources: { en: { common: commonEn } },
})

describe('LevelrailLoader', () => {
  it('announces itself as a named status and sizes by variant', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <LevelrailLoader size="page" />
      </I18nextProvider>,
    )
    const el = screen.getByRole('status', { name: 'Loading' })
    expect(el).toHaveClass('size-14')
  })

  it('hides from assistive tech when decorative', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <LevelrailLoader size="inline" decorative />
      </I18nextProvider>,
    )
    expect(screen.queryByRole('status')).toBeNull()
  })
})
