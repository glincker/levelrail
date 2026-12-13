import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import riskyEn from '../../../locales/en/riskyApprovals.json'
import { SettingConflictError } from '../../../queries/runtimeSettings'
import { RiskyApprovalsSwitch } from './RiskyApprovalsSwitch'

const mutateAsync = vi.fn()
const refetch = vi.fn()
let value: string[] = []
const UPDATED = '2026-12-13T10:00:00Z'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))
vi.mock('../../../queries/runtimeSettings', () => ({
  useRuntimeSettings: () => ({
    isPending: false,
    error: null,
    refetch,
    data: {
      settings: [
        { key: 'approvals.risky_projects', value, updated_at: UPDATED },
      ],
    },
  }),
  useSetRuntimeSetting: () => ({
    mutateAsync,
    isPending: false,
    error: null,
  }),
  SettingConflictError: class extends Error {
    current: { value: string[]; updated_at: string }
    constructor(
      message: string,
      current: { value: string[]; updated_at: string },
    ) {
      super(message)
      this.current = current
    }
  },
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
  mutateAsync.mockReset()
  mutateAsync.mockResolvedValue({})
  refetch.mockReset()
})

describe('RiskyApprovalsSwitch', () => {
  it('adds this project and keeps the others', async () => {
    value = ['other']
    render(<RiskyApprovalsSwitch projectId="p1" />)
    await userEvent.click(screen.getByRole('switch'))
    await waitFor(() =>
      expect(mutateAsync).toHaveBeenCalledWith({
        key: 'approvals.risky_projects',
        value: ['other', 'p1'],
        expectUpdatedAt: UPDATED,
      }),
    )
  })

  it('removes only this project', async () => {
    value = ['other', 'p1', 'third']
    render(<RiskyApprovalsSwitch projectId="p1" />)
    expect(screen.getByRole('switch')).toBeChecked()
    await userEvent.click(screen.getByRole('switch'))
    await waitFor(() =>
      expect(mutateAsync).toHaveBeenCalledWith({
        key: 'approvals.risky_projects',
        value: ['other', 'third'],
        expectUpdatedAt: UPDATED,
      }),
    )
  })

  it('retries once on the current list after a conflict, then reloads', async () => {
    value = ['other']
    const current = { value: ['other', 'new'], updated_at: 'T2' }
    mutateAsync.mockRejectedValue(
      new SettingConflictError('x', current as never),
    )
    render(<RiskyApprovalsSwitch projectId="p1" />)
    await userEvent.click(screen.getByRole('switch'))
    expect(await screen.findByText(riskyEn.conflict)).toBeInTheDocument()
    expect(mutateAsync).toHaveBeenCalledTimes(2)
    expect(mutateAsync).toHaveBeenLastCalledWith({
      key: 'approvals.risky_projects',
      value: ['other', 'new', 'p1'],
      expectUpdatedAt: 'T2',
    })
    expect(refetch).toHaveBeenCalled()
  })
})
