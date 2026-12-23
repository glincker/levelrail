import { describe, expect, it } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { LatencyPill } from './InfraCanvasLatency'

describe('LatencyPill', () => {
  it('shows p95 and error share as text', () => {
    renderWithQueryI18n(
      <LatencyPill latency={{ p95Ms: 80, errorPercent: 2, level: 'ok' }} />,
    )
    expect(screen.getByText('p95 80 ms, 2% err')).toBeTruthy()
  })

  it('names the level in text for slow edges', () => {
    renderWithQueryI18n(
      <LatencyPill latency={{ p95Ms: 900, errorPercent: 0, level: 'warn' }} />,
    )
    expect(screen.getByText(/p95 900 ms/)).toBeTruthy()
    expect(screen.getByText('slow')).toBeTruthy()
  })

  it('shows median next to p95 when the server sends it', () => {
    renderWithQueryI18n(
      <LatencyPill
        latency={{ p50Ms: 12, p95Ms: 80, errorPercent: 0, level: 'ok' }}
      />,
    )
    expect(screen.getByText('p50 12 ms / p95 80 ms')).toBeTruthy()
  })
})
