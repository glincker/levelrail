import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import updatesEn from '../../../locales/en/updates.json'
import { UpdateStatusView } from './UpdateStatusView'
import {
  canCancelRun,
  deriveUpgradePhase,
  expectedQuietMs,
  type UpgradePhase,
  type UpgradePhaseInput,
} from './updateState'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['updates'],
  defaultNS: 'updates',
  resources: { en: { updates: updatesEn } },
  interpolation: { escapeValue: false },
})

const base: UpgradePhaseInput = {
  latestVersion: 'v0.4.0',
  updateAvailable: false,
}

describe('upgrade state machine', () => {
  const cases: Array<[string, Partial<UpgradePhaseInput>, UpgradePhase]> = [
    ['up to date', {}, 'upToDate'],
    ['available', { updateAvailable: true }, 'available'],
    ['scheduled', { updateAvailable: true, scheduleActive: true }, 'scheduled'],
    ['checking', { checking: true }, 'checking'],
    ['check failed', { checkFailed: true }, 'checkFailed'],
    ['no releases', { latestVersion: null }, 'noReleases'],
    ['host binary edge', { hostBinaryEdge: true }, 'hostBinary'],
    ['downloading', { running: true, step: 'verify_checksum' }, 'downloading'],
    ['backing up', { running: true, step: 'backup' }, 'backingUp'],
    ['restarting', { running: true, step: 'swap' }, 'restarting'],
    [
      'silent after backup is a restart',
      { running: true, step: 'backup', unreachable: true },
      'restarting',
    ],
    [
      'silent during download stays downloading',
      { running: true, step: 'download', unreachable: true },
      'downloading',
    ],
    ['verifying', { running: true, step: 'health' }, 'verifying'],
    [
      'a run beats an old outcome',
      { running: true, outcome: 'failed' },
      'downloading',
    ],
    ['done', { outcome: 'succeeded' }, 'done'],
    ['failed', { outcome: 'refused' }, 'failed'],
    ['rolled back', { outcome: 'rolled_back' }, 'rolledBack'],
  ]
  it.each(cases)('%s', (_n, over, want) => {
    expect(deriveUpgradePhase({ ...base, ...over })).toBe(want)
  })

  it('offers cancel only while the server still allows it', () => {
    const run = { step: 'backup', unreachable: false }
    expect(canCancelRun(run)).toBe(true)
    expect(canCancelRun({ ...run, serverCanCancel: false })).toBe(false)
    expect(canCancelRun({ ...run, unreachable: true })).toBe(false)
    expect(canCancelRun({ ...run, step: 'start', serverCanCancel: true })).toBe(
      false,
    )
  })

  it('takes the expected quiet time from the server, else the fallback', () => {
    expect(expectedQuietMs(90, 15, 1)).toBe(90_000)
    expect(expectedQuietMs(undefined, undefined, 7)).toBe(7)
  })
})

describe('UpdateStatusView', () => {
  function view(phase: UpgradePhase, summary?: string) {
    render(
      <I18nextProvider i18n={testI18n}>
        <UpdateStatusView
          phase={phase}
          brandName="Acme"
          latestVersion="v0.4.0"
          edge={false}
          lastChecked="2m ago"
          errorMessage="boom"
          summary={summary}
        />
      </I18nextProvider>,
    )
  }

  it('leads with the ready version, why it waits and when it was checked', () => {
    view('available', 'Installs tonight')
    expect(screen.getByText('Update available')).toBeTruthy()
    expect(
      screen.getByRole('heading', { name: 'Acme v0.4.0 is ready' }),
    ).toBeTruthy()
    expect(screen.getByText('Installs tonight')).toBeTruthy()
    expect(screen.getByText('Last checked 2m ago')).toBeTruthy()
  })

  it('explains a failed check with the error message', () => {
    view('checkFailed')
    expect(screen.getByRole('alert').textContent).toContain('boom')
  })

  it('says so when up to date', () => {
    view('upToDate')
    expect(
      screen.getByRole('heading', { name: 'Acme is up to date' }),
    ).toBeTruthy()
  })
})
