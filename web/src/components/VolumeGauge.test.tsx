import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { VolumeGauge } from './VolumeGauge'
import appFilesEn from '../locales/en/appFiles.json'
import type { VolumeUsage } from '../queries/volumeUsage'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['appFiles'],
  defaultNS: 'appFiles',
  resources: { en: { appFiles: appFilesEn } },
  interpolation: { escapeValue: false },
})

function gauge(usage: VolumeUsage | undefined) {
  return render(
    <I18nextProvider i18n={testI18n}>
      <VolumeGauge usage={usage} name="data" />
    </I18nextProvider>,
  )
}

const base: VolumeUsage = { app: 'web', volume: 'data', status: 'ok' }

describe('VolumeGauge', () => {
  it('maps percent to the shared pressure levels', () => {
    const low = gauge({ ...base, percent: 40, used_bytes: 1024 })
    expect(low.container.querySelector('[data-level="ok"]')).not.toBeNull()
    low.unmount()
    const warn = gauge({ ...base, percent: 85 })
    expect(screen.getByText('Getting full')).toBeInTheDocument()
    warn.unmount()
    gauge({ ...base, percent: 95 })
    expect(screen.getByText('Almost full')).toBeInTheDocument()
  })

  it('shows unmeasured text and nothing without data', () => {
    const a = gauge({ ...base, status: 'unmeasured' })
    expect(screen.getByText('Not measured yet')).toBeInTheDocument()
    a.unmount()
    const b = gauge(undefined)
    expect(b.container).toBeEmptyDOMElement()
  })
})
