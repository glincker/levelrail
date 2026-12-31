import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import deployDetailEn from '../../locales/en/deployDetail.json'
import type { DeployAttempt } from '../../types/deployAttempt'
import { DeployLiveStatus } from './DeployLiveStatus'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['deployDetail'],
  defaultNS: 'deployDetail',
  resources: { en: { deployDetail: deployDetailEn } },
  interpolation: { escapeValue: false },
})

function attempt(
  status: DeployAttempt['status'],
  startedAt: number,
  seconds?: number,
): DeployAttempt {
  return {
    id: String(startedAt),
    status,
    started_at: new Date(startedAt).toISOString(),
    finished_at:
      seconds === undefined
        ? undefined
        : new Date(startedAt + seconds * 1000).toISOString(),
  } as DeployAttempt
}

function show(successes: number) {
  vi.spyOn(Date, 'now').mockReturnValue(1_080_000)
  const current = attempt('running', 1_000_000)
  const earlier = [100, 120, 200]
    .slice(0, successes)
    .map((s, i) => attempt('succeeded', i * 1000, s))
  render(
    <I18nextProvider i18n={testI18n}>
      <DeployLiveStatus
        transport="sse"
        connectionState="open"
        lastEventAt={null}
        retryAt={null}
        onRetry={() => {}}
        finished={false}
        attempt={current}
        attempts={[current, ...earlier]}
      />
    </I18nextProvider>,
  )
}

describe('DeployLiveStatus running time', () => {
  afterEach(() => vi.restoreAllMocks())

  it('shows the usual time from three earlier successes', () => {
    show(3)
    expect(
      screen.getByText('running 1m 20s, usually about 2m 0s'),
    ).toBeDefined()
  })

  it('shows elapsed only with fewer than three', () => {
    show(2)
    expect(screen.getByText('running 1m 20s')).toBeDefined()
  })
})
