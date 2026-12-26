import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { ReplicaFitHint } from './ReplicaFitHint'
import resourcesEn from '../locales/en/resources.json'

const reading = vi.hoisted(() => ({ free: 0, has: true }))
vi.mock('../queries/nodeCapacity', () => ({
  useNodeCapacity: () => ({
    data: {
      has_reading: reading.has,
      status: {
        metrics: [{ name: 'memory', free: reading.free, total: 4 * 1024 ** 3 }],
      },
    },
  }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['resources'],
  resources: { en: { resources: resourcesEn } },
  interpolation: { escapeValue: false },
})

function renderHint() {
  render(
    <I18nextProvider i18n={i18n}>
      <ReplicaFitHint
        nodeId="n1"
        nodeName="box"
        needBytes={512 * 1024 ** 2}
        fromLimit
      />
    </I18nextProvider>,
  )
}

describe('ReplicaFitHint', () => {
  it('says what is free when another copy fits', () => {
    reading.free = 2 * 1024 ** 3
    renderHint()
    expect(screen.getByText(/box has .* memory free/)).toBeTruthy()
    expect(screen.queryByText('See server')).toBeNull()
  })

  it('warns and links the server when it may not fit', () => {
    reading.free = 100 * 1024 ** 2
    renderHint()
    expect(screen.getByText(/may not fit/)).toBeTruthy()
    expect(screen.getByText('See server')).toBeTruthy()
  })

  it('stays silent without a reading', () => {
    reading.has = false
    renderHint()
    expect(screen.queryByRole('status')).toBeNull()
    reading.has = true
  })
})
