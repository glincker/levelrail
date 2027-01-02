import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { NodeDoctorCard } from './NodeDoctorCard'
import '@/test/allI18n'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

const doctor = vi.hoisted<{ value: Record<string, unknown> }>(() => ({
  value: { isPending: true, isError: false },
}))

vi.mock('../../queries/nodeInsight', () => ({
  useNodeDoctor: () => doctor.value,
}))
vi.mock('../../queries/nodeOnboarding', () => ({
  useNodeOnboarding: () => ({
    data: {
      os: { name: 'Ubuntu 20.04 LTS', kernel: '5.4.0' },
      checks: [{ id: 'os_eol', status: 'warn', detail: 'reached end of life' }],
    },
  }),
}))

describe('NodeDoctorCard', () => {
  it('shows the distribution and warns about end of support without opening', () => {
    render(<NodeDoctorCard nodeId="n1" />)
    expect(screen.getByText(/Ubuntu 20\.04 LTS, .*5\.4\.0/)).toBeTruthy()
    expect(screen.getByRole('alert').textContent).toContain('end of life')
  })

  it('offers a Run checks button with a not-run line', () => {
    render(<NodeDoctorCard nodeId="n1" />)
    expect(screen.getByRole('button', { name: /run/i })).toBeTruthy()
    expect(screen.getByText(/notRun|not been run/)).toBeTruthy()
  })

  it('can run the checks again after no answer', () => {
    const refetch = vi.fn()
    doctor.value = {
      isPending: false,
      isError: true,
      error: new Error('boom'),
      refetch,
    }
    renderWithQueryI18n(<NodeDoctorCard nodeId="n1" />)
    fireEvent.click(screen.getByRole('button', { name: /run checks/i }))
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(refetch).toHaveBeenCalledOnce()
  })
})
