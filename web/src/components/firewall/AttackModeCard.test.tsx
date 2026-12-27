import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import firewallEn from '../../locales/en/firewall.json'
import { AttackModeCard } from './AttackModeCard'

vi.mock('../../queries/firewallEdge', () => ({
  useFirewallStatus: () => ({
    data: undefined,
    error: new Error('status unavailable'),
    refetch: vi.fn(),
  }),
  useStartFirewallAttack: () => ({ mutate: vi.fn(), isPending: false }),
  useStopFirewallAttack: () => ({ mutate: vi.fn(), isPending: false }),
}))

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['firewall'],
  defaultNS: 'firewall',
  resources: { en: { firewall: firewallEn } },
  interpolation: { escapeValue: false },
})

describe('AttackModeCard', () => {
  it('says when the current state could not be loaded', () => {
    render(<AttackModeCard />)
    expect(screen.getByText('status unavailable')).toBeTruthy()
  })
})
