import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import { ContextSizeHint } from '../deployDetail/ContextSizeHint'
import { DeployLogSearch } from '../deployHistory/DeployLogSearch'
import { ImageSizeCard } from '../deployHistory/ImageSizeCard'
import { DeliveryFailuresCard } from './DeliveryFailuresCard'

const m = vi.hoisted(() => {
  const result: { data?: unknown; error?: Error; isFetching?: boolean } = {}
  return { result, query: vi.fn() }
})

vi.mock('../../i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (key: string, o?: object) =>
    o ? `${key} ${JSON.stringify(o)}` : key,
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))
vi.mock('../../queries/deliveryFailures', () => ({
  useDeliveryFailures: () => m.result,
}))
vi.mock('../../queries/imageHistory', () => ({
  useImageHistory: () => m.result,
}))
vi.mock('../../queries/deployLogSearch', () => ({
  useDeployLogSearch: (_app: string, q: string) => {
    m.query(q)
    return m.result
  },
}))

const failures = <DeliveryFailuresCard app="a" window="7d" />

beforeEach(() => {
  m.result = {}
  m.query.mockClear()
})

describe('deploy and delivery cards', () => {
  it('failures card: hidden while loading or empty, then error and reasons', () => {
    const { container, rerender } = render(failures)
    expect(container).toBeEmptyDOMElement()
    m.result = { data: { reasons: [], total: 0 } }
    rerender(<DeliveryFailuresCard app="a" window="7d" />)
    expect(container).toBeEmptyDOMElement()
    m.result = { error: new Error('x') }
    rerender(<DeliveryFailuresCard app="a" window="7d" />)
    expect(screen.getByText('loadError')).toBeInTheDocument()
    m.result = {
      data: { total: 2, reasons: [{ code: 'other', count: 2 }] },
    }
    rerender(<DeliveryFailuresCard app="a" window="7d" />)
    expect(screen.getByRole('region', { name: 'title' })).toHaveTextContent(
      'other',
    )
  })

  it('image size card: nothing without points, warns on growth, shows errors', () => {
    const { container, rerender } = render(<ImageSizeCard appName="a" />)
    expect(container).toBeEmptyDOMElement()
    m.result = {
      data: {
        warn_percent: 20,
        points: [{ deploy_id: 'd', bytes: 2048, delta_bytes: 1, grew: true }],
      },
    }
    rerender(<ImageSizeCard appName="a" />)
    expect(screen.getByRole('img')).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('grew')
    m.result = { error: new Error('x') }
    rerender(<ImageSizeCard appName="a" />)
    expect(screen.getByRole('alert')).toHaveTextContent('loadError')
  })

  it('log search: submits trimmed text and reports empty, matches and error', async () => {
    const { rerender } = render(<DeployLogSearch appName="a" />)
    await userEvent.type(screen.getByRole('searchbox'), ' boom {Enter}')
    expect(m.query).toHaveBeenLastCalledWith('boom')
    m.result = { isFetching: true }
    rerender(<DeployLogSearch appName="a" />)
    expect(screen.getByRole('button')).toBeDisabled()
    m.result = { data: { matches: [], searched: 3 } }
    rerender(<DeployLogSearch appName="a" />)
    expect(screen.getByRole('status')).toHaveTextContent('none')
    m.result = {
      data: {
        matches: [
          {
            deploy_id: 'd',
            line: 1,
            started_at: '2026-01-01T00:00:00Z',
            text: 'boom here',
          },
        ],
      },
    }
    rerender(<DeployLogSearch appName="a" />)
    expect(screen.getByText('boom here')).toBeInTheDocument()
    m.result = { error: new Error('x') }
    rerender(<DeployLogSearch appName="a" />)
    expect(screen.getByRole('alert')).toHaveTextContent('loadError')
  })

  it('context hint appears only when the log says the context is too big', () => {
    const { container, rerender } = render(<ContextSizeHint lines={[]} />)
    expect(container).toBeEmptyDOMElement()
    rerender(
      <ContextSizeHint
        lines={
          [
            { line: 'build context: 900 MB in 4 files; largest: node_modules' },
            { line: 'build context is over 500 MB: x' },
          ] as never
        }
      />,
    )
    expect(screen.getByRole('alert')).toHaveTextContent('900 MB')
    expect(screen.getByRole('alert')).toHaveTextContent('node_modules')
  })
})
