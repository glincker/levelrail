import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import unsavedEn from '../../locales/en/unsavedData.json'
import UnsavedAppsSection from './UnsavedAppsSection'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, ...rest }: { children: ReactNode }) => (
    <a href="/x" aria-label={(rest as { 'aria-label'?: string })['aria-label']}>
      {children}
    </a>
  ),
}))
vi.mock('../../queries/unsavedData', () => ({
  useUnsavedFleet: () => ({
    isPending: false,
    isError: false,
    data: {
      checking: false,
      items: ['a', 'b', 'c', 'd'].map((n) => ({
        app: `app-${n}`,
        status: 'incomplete',
      })),
    },
  }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['unsavedData'],
  defaultNS: 'unsavedData',
  resources: { en: { unsavedData: unsavedEn } },
  interpolation: { escapeValue: false },
})

describe('UnsavedAppsSection unchecked apps', () => {
  it('shows the first rows with a button for the rest', () => {
    render(
      <I18nextProvider i18n={testI18n}>
        <UnsavedAppsSection />
      </I18nextProvider>,
    )
    expect(screen.getByText('app-a')).toBeTruthy()
    expect(screen.queryByText('app-d')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Show all (4)' }))
    expect(screen.getByText('app-d')).toBeTruthy()
  })
})
