import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import fixitEn from '../locales/en/fixit.json'
import type { StuckReport } from '../queries/stuck'
import { StuckPanel } from './StuckPanel'

const report: StuckReport = {
  kind: 'app',
  name: 'web',
  ready: false,
  stuck: true,
  not_ready_seconds: 600,
  threshold_seconds: 300,
  timeline: [],
  causes: [],
}
vi.mock('../queries/stuck', async (orig) => ({
  ...(await orig<typeof import('../queries/stuck')>()),
  useStuck: () => ({ data: report, refetch: vi.fn(), isFetching: false }),
}))

async function renderPanel(defaultOpen?: boolean) {
  const i18n = i18next.createInstance()
  await i18n.use(initReactI18next).init({
    lng: 'en',
    resources: { en: { fixit: fixitEn } },
    interpolation: { escapeValue: false },
  })
  return render(
    <I18nextProvider i18n={i18n}>
      <StuckPanel kind="app" name="web" defaultOpen={defaultOpen} />
    </I18nextProvider>,
  )
}

async function setup(defaultOpen?: boolean) {
  await renderPanel(defaultOpen)
  return screen.getByRole('button', { expanded: undefined })
}

describe('StuckPanel defaultOpen', () => {
  it('opens itself when stuck by default', async () => {
    const btn = await setup()
    expect(btn.getAttribute('aria-expanded')).toBe('true')
  })

  it('stays collapsed on sub pages', async () => {
    const btn = await setup(false)
    expect(btn.getAttribute('aria-expanded')).toBe('false')
  })
})

describe('StuckPanel below the threshold', () => {
  it('renders nothing without a cause', async () => {
    report.stuck = false
    const { container } = await renderPanel()
    expect(container).toBeEmptyDOMElement()
    report.stuck = true
  })
})
