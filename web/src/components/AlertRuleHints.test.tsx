import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import { ALERT_RULE_DEFAULT_VALUES } from '@/lib/alertRuleForm'
import alertUiEn from '../locales/en/alertUi.json'
import { usageStats } from '../lib/usageStats'
import { AlertOutcomeLine } from './AlertRuleHints'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['alertUi'],
  defaultNS: 'alertUi',
  resources: { en: { alertUi: alertUiEn } },
  interpolation: { escapeValue: false },
})

const at = (hour: number, value: number) => ({
  timestamp: new Date(Date.UTC(2026, 0, 1, hour)).toISOString(),
  value,
})

describe('usageStats', () => {
  it('suggests above the peak', () => {
    const stats = usageStats([at(0, 100), at(24, 180), at(48, 310)])
    expect(stats?.usual).toBe(180)
    expect(stats?.peak).toBe(310)
    expect(stats?.suggested).toBeGreaterThan(310)
  })

  it('suggests nothing from a short history', () => {
    expect(usageStats([at(0, 100), at(2, 300)])).toBeNull()
  })
})

describe('AlertOutcomeLine', () => {
  const values = {
    ...ALERT_RULE_DEFAULT_VALUES,
    name: 'cpu',
    metric: 'cpu_percent',
  }

  it('warns in the same line without a channel', () => {
    render(<AlertOutcomeLine appName="api" values={values} />)
    expect(screen.getByText(/no channel.*api.*above/i)).toBeTruthy()
  })

  it('names the channel', () => {
    render(
      <AlertOutcomeLine
        appName="api"
        values={values}
        channel={{ name: '#ops', kind: 'slack' }}
      />,
    )
    expect(screen.getByText(/message on .*#ops when api/i)).toBeTruthy()
  })

  it('is hidden while the form is invalid', () => {
    const { container } = render(
      <AlertOutcomeLine appName="api" values={{ ...values, name: '' }} />,
    )
    expect(container.firstChild).toBeNull()
  })
})
