import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import updatesEn from '../../../locales/en/updates.json'
import { deriveActions } from '@/lib/upgradeControl'
import {
  UpgradeLiveProgress,
  type UpgradeLiveProgressProps,
} from './UpgradeLiveProgress'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['updates'],
  defaultNS: 'updates',
  resources: { en: { updates: updatesEn } },
  interpolation: { escapeValue: false },
})

const props: UpgradeLiveProgressProps = {
  stage: 'download',
  step: 'download',
  percent: 20,
  slow: false,
  startedAtMs: 0,
  lastProgressMs: 0,
  now: 90_000,
  stalled: false,
  reconnecting: false,
  actions: deriveActions({
    running: true,
    stalled: false,
    failed: false,
    updateAvailable: true,
    canApply: true,
    step: 'download',
  }),
  busy: false,
  onCancel: vi.fn(),
  onRetry: vi.fn(),
  onRestart: vi.fn(),
  onRetryNow: vi.fn(),
}

function view(over: Partial<UpgradeLiveProgressProps>) {
  return render(
    <I18nextProvider i18n={i18n}>
      <UpgradeLiveProgress {...props} {...over} />
    </I18nextProvider>,
  )
}

describe('UpgradeLiveProgress', () => {
  it('shows the server explanation of a stall', () => {
    view({ stalled: true, message: 'no data has arrived' })
    expect(screen.getByText('no data has arrived')).toBeTruthy()
  })

  it('shows bytes and percent when the total is known', () => {
    view({ downloadedBytes: 512 * 1024, totalBytes: 1024 * 1024 })
    expect(screen.getByText(/512 KiB of 1.0 MiB \(50%\)/)).toBeTruthy()
  })

  it('marks the current stage in the stepper', () => {
    view({ stage: 'backup', step: 'backup' })
    expect(
      screen.getByText('Back up', { selector: 'li span' }).closest('li'),
    ).toHaveAttribute('aria-current', 'step')
  })

  it('treats a restart as calm, not as an error', () => {
    view({ stage: 'restart', step: 'start', reconnecting: true })
    expect(screen.queryByRole('alert')).toBeNull()
    expect(screen.getByRole('status').textContent).toContain('reconnects')
  })

  it('shows the stuck callout with all three actions', () => {
    view({
      stalled: true,
      actions: deriveActions({
        running: true,
        stalled: true,
        failed: false,
        updateAvailable: true,
        canApply: true,
        step: 'download',
      }),
    })
    expect(screen.getByRole('alert').textContent).toContain('looks stuck')
    expect(screen.getByRole('button', { name: 'Cancel update' })).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Restart server' })).toBeTruthy()
  })

  it('disables Cancel and says Cancelling when cancel was requested', () => {
    view({
      stalled: true,
      actions: deriveActions({
        running: true,
        stalled: true,
        failed: false,
        updateAvailable: true,
        canApply: true,
        step: 'download',
        cancelRequested: true,
      }),
    })
    const btn = screen.getByRole('button', { name: 'Cancelling...' })
    expect((btn as HTMLButtonElement).disabled).toBe(true)
  })

  it('offers Retry now once a restart overruns', () => {
    view({ stage: 'restart', reconnecting: true, slow: true })
    expect(screen.getByRole('button', { name: 'Retry now' })).toBeTruthy()
  })
})
