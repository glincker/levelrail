import { cleanup, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/nodeMaintenance.json'
import { NodeMaintenanceNotice } from './NodeMaintenanceNotice'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['nodeMaintenance'],
  defaultNS: 'nodeMaintenance',
  resources: { en: { nodeMaintenance: en } },
  interpolation: { escapeValue: false },
})

const useNodeMaintenance = vi.fn()
vi.mock('../../queries/nodeMaintenance', () => ({
  useNodeMaintenance: (id: string) => useNodeMaintenance(id) as unknown,
}))

function win(state: string, reason: string, startsAt: string) {
  return {
    id: reason,
    state,
    reason,
    starts_at: startsAt,
    ends_at: '2027-01-09T00:00:00Z',
  }
}

describe('NodeMaintenanceNotice', () => {
  afterEach(() => {
    cleanup()
    useNodeMaintenance.mockReset()
  })

  it('renders nothing without windows', () => {
    useNodeMaintenance.mockReturnValue({ data: [] })
    const { container } = render(<NodeMaintenanceNotice nodeId="n1" />)
    expect(container).toBeEmptyDOMElement()
  })

  it('shows the soonest upcoming window', () => {
    useNodeMaintenance.mockReturnValue({
      data: [
        win('pending', 'later', '2027-01-08T00:00:00Z'),
        win('pending', 'sooner', '2027-01-02T00:00:00Z'),
      ],
    })
    render(<NodeMaintenanceNotice nodeId="n1" />)
    expect(screen.getByText(/Next window starts/)).toBeInTheDocument()
    expect(screen.getByText('sooner')).toBeInTheDocument()
    expect(screen.queryByText('later')).not.toBeInTheDocument()
  })

  it('prefers the open window', () => {
    useNodeMaintenance.mockReturnValue({
      data: [
        win('pending', 'later', '2027-01-08T00:00:00Z'),
        win('active', 'now', '2027-01-01T00:00:00Z'),
      ],
    })
    render(<NodeMaintenanceNotice nodeId="n1" />)
    expect(screen.getByText(/Open until/)).toBeInTheDocument()
    expect(screen.getByText('now')).toBeInTheDocument()
  })
})
