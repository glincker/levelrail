import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import riskyEn from '../../../locales/en/riskyApprovals.json'
import { RiskyApprovalsSwitch } from './RiskyApprovalsSwitch'

const mutate = vi.fn()
let value: string[] = []

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))
vi.mock('../../../queries/runtimeSettings', () => ({
  useRuntimeSettings: () => ({
    isPending: false,
    error: null,
    refetch: vi.fn(),
    data: { settings: [{ key: 'approvals.risky_projects', value }] },
  }),
  useSetRuntimeSetting: () => ({ mutate, isPending: false, error: null }),
}))

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['riskyApprovals'],
  defaultNS: 'riskyApprovals',
  resources: { en: { riskyApprovals: riskyEn } },
  interpolation: { escapeValue: false },
})

beforeEach(() => {
  mutate.mockReset()
})

describe('RiskyApprovalsSwitch', () => {
  it('adds this project and keeps the others', async () => {
    value = ['other']
    render(<RiskyApprovalsSwitch projectId="p1" />)
    await userEvent.click(screen.getByRole('switch'))
    expect(mutate).toHaveBeenCalledWith({
      key: 'approvals.risky_projects',
      value: ['other', 'p1'],
    })
  })

  it('removes only this project', async () => {
    value = ['other', 'p1', 'third']
    render(<RiskyApprovalsSwitch projectId="p1" />)
    expect(screen.getByRole('switch')).toBeChecked()
    await userEvent.click(screen.getByRole('switch'))
    expect(mutate).toHaveBeenCalledWith({
      key: 'approvals.risky_projects',
      value: ['other', 'third'],
    })
  })
})
