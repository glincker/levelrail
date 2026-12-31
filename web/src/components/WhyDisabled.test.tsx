import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import commonEn from '../locales/en/common.json'
import { WhyDisabled } from './WhyDisabled'

void i18next.use(initReactI18next).init({
  lng: 'en',
  ns: ['common'],
  defaultNS: 'common',
  resources: { en: { common: commonEn } },
})

describe('WhyDisabled', () => {
  it('states the first reason only', () => {
    render(<WhyDisabled reasons={[false, 'name', 'port']} />)
    expect(screen.getByRole('status').textContent).toBe('Enter a name.')
  })

  it('is silent when nothing blocks', () => {
    const { container } = render(<WhyDisabled reasons={[false, null]} />)
    expect(container.textContent).toBe('')
  })
})
