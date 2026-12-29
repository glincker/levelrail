import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DiskPressureBanner } from './DiskPressureBanner'
import '@/test/allI18n'

const useDockerHealthPoll = vi.fn()
vi.mock('../queries/systemStatus', () => ({
  useDockerHealthPoll: () => useDockerHealthPoll() as unknown,
}))
vi.mock('../queries/diskFloors', () => ({ useDiskFloors: () => ({}) }))
const useDiskHistory = vi.fn<() => unknown>(() => ({}))
vi.mock('../queries/diskHistory', () => ({
  useDiskHistory: () => useDiskHistory(),
}))
vi.mock('../queries/fixit', () => ({
  useFixForCheck: () => undefined,
}))
const useRouter = vi.fn<() => unknown>(() => null)
vi.mock('@tanstack/react-router', () => ({
  useRouter: () => useRouter(),
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))
vi.mock('./CleanUpDockerDialog', () => ({
  CleanUpDockerDialog: () => <button type="button">Clean up</button>,
}))

const GB = 1024 ** 3

function status(freeGb: number) {
  return {
    data: {
      data_dir_total_bytes: 100 * GB,
      data_dir_free_bytes: freeGb * GB,
    },
  }
}

describe('DiskPressureBanner', () => {
  afterEach(() => {
    cleanup()
    useDockerHealthPoll.mockReset()
  })

  it('renders nothing while loading or healthy', () => {
    useDockerHealthPoll.mockReturnValue({ data: undefined })
    const { container, rerender } = render(<DiskPressureBanner />)
    expect(container).toBeEmptyDOMElement()
    useDockerHealthPoll.mockReturnValue(status(50))
    rerender(<DiskPressureBanner />)
    expect(container).toBeEmptyDOMElement()
  })

  it('shows the warning level', () => {
    useDockerHealthPoll.mockReturnValue(status(8))
    render(<DiskPressureBanner />)
    expect(screen.getByRole('alert')).toHaveTextContent(
      'Disk space is getting low',
    )
  })

  it('shows the critical level', () => {
    useDockerHealthPoll.mockReturnValue(status(2))
    render(<DiskPressureBanner />)
    expect(screen.getByRole('alert')).toHaveTextContent('Disk almost full')
  })

  it('can be dismissed with a named button', async () => {
    useDockerHealthPoll.mockReturnValue(status(2))
    render(<DiskPressureBanner />)
    await userEvent
      .setup()
      .click(screen.getByRole('button', { name: 'Dismiss for now' }))
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('adds a forecast only with enough history', () => {
    useDockerHealthPoll.mockReturnValue(status(8))
    useDiskHistory.mockReturnValue({
      data: { forecast: { days_until_full: 12.4, basis_days: 6 } },
    })
    const { rerender } = render(<DiskPressureBanner />)
    expect(screen.getByRole('alert')).not.toHaveTextContent('Full in about')
    useDiskHistory.mockReturnValue({
      data: { forecast: { days_until_full: 12.4, basis_days: 7 } },
    })
    rerender(<DiskPressureBanner />)
    expect(screen.getByRole('alert')).toHaveTextContent('Full in about 12 days')
  })

  it('names the soonest date when there is a range', () => {
    useDockerHealthPoll.mockReturnValue(status(8))
    useDiskHistory.mockReturnValue({
      data: {
        forecast: {
          days_until_full: 30,
          days_until_full_min: 20,
          days_until_full_max: 45,
          basis_days: 7,
        },
      },
    })
    render(<DiskPressureBanner />)
    expect(screen.getByRole('alert')).toHaveTextContent('Full in about 20 days')
  })

  it('drops the self link on the storage page', () => {
    useRouter.mockReturnValue({})
    useDockerHealthPoll.mockReturnValue(status(8))
    const { rerender } = render(<DiskPressureBanner />)
    expect(screen.getByText('See what uses disk')).toBeInTheDocument()
    rerender(<DiskPressureBanner onStoragePage />)
    expect(screen.queryByText('See what uses disk')).not.toBeInTheDocument()
    useRouter.mockReturnValue(null)
  })
})
