import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import deploysEn from '../../locales/en/deploys.json'
import { DeploysPerDay } from './DeploysPerDay'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['deploys'],
  defaultNS: 'deploys',
  resources: { en: { deploys: deploysEn } },
  interpolation: { escapeValue: false },
})

describe('DeploysPerDay', () => {
  it('reads each day in words and filters to it on click', async () => {
    const onDay = vi.fn()
    render(
      <DeploysPerDay
        days={[{ date: '2026-09-26', total: 3, succeeded: 2, failed: 1 }]}
        onDay={onDay}
      />,
    )
    await userEvent.click(
      screen.getByRole('button', { name: /2 succeeded, 1 failed/i }),
    )
    expect(onDay).toHaveBeenCalledWith(
      '2026-09-26T00:00:00.000Z',
      '2026-09-27T00:00:00.000Z',
    )
  })
})
