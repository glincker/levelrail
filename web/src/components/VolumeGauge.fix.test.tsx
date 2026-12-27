import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { VolumeGauge } from './VolumeGauge'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('@tanstack/react-router', () => ({
  useRouter: () => null,
  Link: () => null,
}))

const base = { app: 'web', volume: 'data', status: 'ok' as const }

describe('VolumeGauge fix links', () => {
  it('links to sizing only when the volume is filling up', () => {
    const low = render(
      <VolumeGauge usage={{ ...base, percent: 40 }} name="data" />,
    )
    expect(screen.queryByText('volumeGrow.title')).toBeNull()
    low.unmount()
    render(<VolumeGauge usage={{ ...base, percent: 95 }} name="data" />)
    expect(screen.getByText('volumeGrow.title').getAttribute('href')).toBe(
      '#volume-grow',
    )
  })
})
