import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import getStartedEn from '../../locales/en/getStarted.json'
import { FirstRunNextCard } from './FirstRunNextCard'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to, ...rest }: { children: ReactNode; to: string }) => (
    <a href={to} {...rest}>
      {children}
    </a>
  ),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { getStarted: getStartedEn } },
  interpolation: { escapeValue: false },
})

function renderCard(state: Parameters<typeof FirstRunNextCard>[0]['state']) {
  return render(
    <I18nextProvider i18n={i18n}>
      <FirstRunNextCard name="sample-app" state={state} />
    </I18nextProvider>,
  )
}

describe('FirstRunNextCard', () => {
  it('renders the primary for the first pending step', () => {
    const { container } = renderCard({ hasDomain: true })
    const primary = container.querySelector('[data-primary]')
    expect(primary?.textContent).toBe('Add a backup target')
    expect(primary?.getAttribute('href')).toBe('/backups')
    expect(screen.getByRole('link', { name: 'Add an alert rule' })).toBeTruthy()
    expect(screen.queryByRole('link', { name: 'Add a domain' })).toBeNull()
  })

  it('hides when every step is done', () => {
    const { container } = renderCard({
      hasDomain: true,
      hasBackup: true,
      hasAlert: true,
    })
    expect(container.querySelector('section')).toBeNull()
  })
})
