import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import {
  TelemetryGauge,
  TelemetryLink,
  TelemetryPanel,
  TelemetryRow,
  TelemetrySection,
} from './TelemetryPanel'

describe('TelemetryPanel', () => {
  afterEach(cleanup)

  it('renders sections with readouts and a state word, not only color', () => {
    render(
      <TelemetryPanel label="Instance telemetry">
        <TelemetrySection title="Health">
          <TelemetryRow label="Version">1.2.3</TelemetryRow>
          <TelemetryLink label="Docker" state="fault" stateText="Offline" />
          <TelemetryLink label="Secrets" state="warn" stateText="Degraded" />
          <TelemetryLink label="Disk" state="ok" stateText="Nominal" />
        </TelemetrySection>
      </TelemetryPanel>,
    )
    expect(
      screen.getByRole('group', { name: 'Instance telemetry' }),
    ).toBeInTheDocument()
    expect(screen.getByText('Offline')).toHaveAttribute('data-state', 'fault')
    expect(screen.getByText('Degraded')).toHaveAttribute('data-state', 'warn')
    expect(screen.getByText('Nominal')).toHaveAttribute('data-state', 'ok')
    expect(screen.getByText('1.2.3')).toBeInTheDocument()
  })

  it('lights segments in proportion and clamps the fraction', () => {
    const { rerender } = render(
      <TelemetryGauge label="Disk" fraction={0.5} valueText="50 of 100 GB" />,
    )
    const meter = screen.getByRole('meter', { name: 'Disk' })
    expect(meter).toHaveAttribute('data-lit', '10')
    expect(meter).toHaveAttribute('aria-valuetext', '50 of 100 GB')
    rerender(<TelemetryGauge label="Disk" fraction={4} valueText="full" />)
    expect(screen.getByRole('meter')).toHaveAttribute('data-lit', '20')
    rerender(
      <TelemetryGauge label="Disk" fraction={Number.NaN} valueText="n/a" />,
    )
    expect(screen.getByRole('meter')).toHaveAttribute('data-lit', '0')
  })
})
