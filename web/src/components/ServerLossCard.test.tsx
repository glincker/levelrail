import { cleanup, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../locales/en/serverLoss.json'
import type { ServerLossReport } from '../queries/serverLoss'
import { ServerLossCard } from './ServerLossCard'

const report = vi.fn<() => ServerLossReport>()

vi.mock('../queries/serverLoss', () => ({
  useServerLoss: () => ({
    isPending: false,
    isError: false,
    data: report(),
  }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['serverLoss'],
  defaultNS: 'serverLoss',
  resources: { en: { serverLoss: en } },
  interpolation: { escapeValue: false },
})

describe('ServerLossCard', () => {
  afterEach(cleanup)

  it('shows what does not fit and never calls an untested backup proven', () => {
    report.mockReturnValue({
      control_plane_lost: true,
      placed: [{ name: 'web', unplaced: 'no room' }],
      data: {
        items: [
          {
            kind: 'volume',
            app: 'web',
            name: 'uploads',
            status: 'never',
            backup_age_seconds: 7200,
          },
        ],
        proven: 0,
        unproven: 1,
        no_backup: 0,
        unknown: 0,
      },
    })
    render(
      <I18nextProvider i18n={testI18n}>
        <ServerLossCard nodeId="n1" />
      </I18nextProvider>,
    )
    expect(screen.getByText('Does not fit: no room')).toBeInTheDocument()
    expect(screen.getByText('Never test restored')).toBeInTheDocument()
    expect(screen.getByText('Newest backup 2 hours ago')).toBeInTheDocument()
    expect(screen.queryByText('Restore proven')).not.toBeInTheDocument()
    expect(
      screen.getByText(/Levelrail itself runs on this server/),
    ).toBeInTheDocument()
  })
})
