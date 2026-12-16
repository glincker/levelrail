import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import freezesEn from '../../locales/en/deployFreezes.json'
import { FreezeDialog } from './FreezeDialog'
import { presetWindow } from '@/lib/deployFreeze'
import { createTestQueryClient } from '@/test/testQueryClient'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['deployFreezes'],
  defaultNS: 'deployFreezes',
  resources: { en: { deployFreezes: freezesEn } },
  interpolation: { escapeValue: false },
})

function renderDialog() {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <FreezeDialog open onOpenChange={() => undefined} freeze={null} />
    </QueryClientProvider>,
  )
}

describe('presetWindow', () => {
  it('ends at 09:00 the next day', () => {
    const now = new Date(2026, 11, 15, 14, 32)
    const { start, end } = presetWindow('tomorrow', now)
    expect(start.getTime()).toBe(new Date(2026, 11, 15, 14, 32).getTime())
    expect(end.getTime()).toBe(new Date(2026, 11, 16, 9, 0).getTime())
  })

  it('spans Friday 18:00 to Monday 09:00', () => {
    const { start, end } = presetWindow('weekend', new Date(2026, 11, 15, 10))
    expect(start.getTime()).toBe(new Date(2026, 11, 18, 18, 0).getTime())
    expect(end.getTime()).toBe(new Date(2026, 11, 21, 9, 0).getTime())
  })

  it('starts now once the weekend has begun', () => {
    const now = new Date(2026, 11, 19, 12)
    const { start, end } = presetWindow('weekend', now)
    expect(start.getTime()).toBe(now.getTime())
    expect(end.getTime()).toBe(new Date(2026, 11, 21, 9, 0).getTime())
  })
})

describe('FreezeDialog', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date(2026, 11, 15, 14, 32))
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('submits the preselected until-tomorrow window as is', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () => Promise.resolve({ id: 'f1' }),
      } as unknown as Response),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderDialog()
    expect(
      screen.getByRole('radio', { name: /Until tomorrow 09:00/ }),
    ).toBeChecked()
    expect(
      screen.getByLabelText('Reason shown to people who deploy'),
    ).toHaveValue('')
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    const calls = fetchMock.mock.calls as unknown as [string, RequestInit][]
    const body = JSON.parse(calls[0]?.[1]?.body as string) as Record<
      string,
      unknown
    >
    expect(body.kind).toBe('once')
    expect(body.name).toBe('Deploy freeze')
    expect(body.starts_at).toBe(new Date(2026, 11, 15, 14, 32).toISOString())
    expect(body.ends_at).toBe(new Date(2026, 11, 16, 9, 0).toISOString())
  })

  it('reveals the date fields for a custom window', () => {
    renderDialog()
    expect(screen.queryByLabelText('Starts')).toBeNull()
    fireEvent.click(screen.getByRole('radio', { name: /Custom/ }))
    expect(screen.getByLabelText('Starts')).toBeVisible()
    expect(screen.getByLabelText('Ends')).toBeVisible()
  })
})
