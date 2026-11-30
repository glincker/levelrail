import type { ReactNode } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import getStartedEn from '../../locales/en/getStarted.json'
import { FirstRunChecklistView } from './FirstRunChecklist'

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

describe('FirstRunChecklistView', () => {
  it('shows each item with its state and a link only for open ones', () => {
    const onHide = vi.fn()
    const { container } = render(
      <I18nextProvider i18n={i18n}>
        <FirstRunChecklistView
          onHide={onHide}
          model={{
            done: 1,
            total: 3,
            items: [
              { stepId: 'first_app', state: 'done', href: '/apps/new' },
              { stepId: 'app_domain', state: 'todo', href: '/domains' },
              { stepId: 'notifications', state: 'skipped', href: '/alerts' },
            ],
          }}
        />
      </I18nextProvider>,
    )
    expect(container.querySelectorAll('li')).toHaveLength(3)
    expect(screen.getByText('1 of 3 done')).toBeTruthy()
    const links = screen.getAllByRole('link')
    expect(links).toHaveLength(1)
    expect(links[0]?.getAttribute('href')).toBe('/domains')
    expect(
      container.querySelector('[data-step="first_app"]')?.textContent,
    ).toContain('(Done)')
    fireEvent.click(screen.getByRole('button', { name: 'Hide for now' }))
    expect(onHide).toHaveBeenCalledTimes(1)
  })
})
