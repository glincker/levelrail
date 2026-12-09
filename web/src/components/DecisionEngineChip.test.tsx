import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DecisionEngineChip } from './DecisionEngineChip'

const useCoreStatus = vi.fn()
vi.mock('../queries/coreStatus', () => ({
  useCoreStatus: () => useCoreStatus() as unknown,
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))

describe('DecisionEngineChip', () => {
  afterEach(() => {
    cleanup()
    useCoreStatus.mockReset()
  })

  it('renders nothing before data arrives', () => {
    useCoreStatus.mockReturnValue({ data: undefined })
    const { container } = render(<DecisionEngineChip />)
    expect(container).toBeEmptyDOMElement()
  })

  it('shows the chip without a banner for the built-in engine', () => {
    useCoreStatus.mockReturnValue({
      data: {
        mode: 'auto',
        engine: 'builtin',
        protocol_version: 1,
        multi_node: false,
      },
    })
    render(<DecisionEngineChip />)
    expect(screen.getByText('decisionEngine.state.builtin')).toBeTruthy()
    expect(screen.queryByText('decisionEngine.frozen.title')).toBeNull()
  })

  it('shows the banner when frozen on a multi-node install', () => {
    useCoreStatus.mockReturnValue({
      data: {
        mode: 'auto',
        engine: 'frozen',
        protocol_version: 1,
        multi_node: true,
      },
    })
    render(<DecisionEngineChip />)
    expect(screen.getByText('decisionEngine.frozen.title')).toBeTruthy()
  })
})
