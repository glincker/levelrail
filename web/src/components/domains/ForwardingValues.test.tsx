import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import { ForwardingValues } from './ForwardingValues'
import domainReachEn from '../../locales/en/domainReach.json'
import liftReachEn from '../../locales/en/liftReach.json'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['domainReach', 'liftReach'],
  resources: {
    en: { domainReach: domainReachEn, liftReach: liftReachEn },
  },
  interpolation: { escapeValue: false },
})

const mutate = vi.fn()
vi.mock('@tanstack/react-query', () => ({
  useQuery: () => ({
    data: {
      rows: [
        {
          name: 'web',
          protocol: 'TCP',
          external_port: 80,
          internal_address: '192.168.1.10',
          internal_port: 80,
        },
      ],
    },
    isLoading: false,
    error: null,
  }),
}))
vi.mock('../../queries/domainReach', () => ({
  forwardingQueryOptions: () => ({}),
  useReachCheck: () => ({ mutate, isPending: false }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/">{children}</a>
  ),
}))

describe('ForwardingValues', () => {
  it('numbers the router steps around the values and checks from outside', () => {
    render(
      <I18nextProvider i18n={testI18n}>
        <ForwardingValues />
      </I18nextProvider>,
    )
    expect(screen.getByText(liftReachEn.steps.open)).toBeTruthy()
    expect(screen.getByText('192.168.1.10:80')).toBeTruthy()
    fireEvent.click(
      screen.getByRole('button', { name: liftReachEn.check.check }),
    )
    expect(mutate).toHaveBeenCalledOnce()
    expect(
      screen.getByRole('link', { name: liftReachEn.check.ddns }),
    ).toBeTruthy()
  })
})
