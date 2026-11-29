import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { HubFilterBar } from './HubFilters'
import { HubNodes } from './HubNodes'
import { HubRunRow } from './HubRunRow'
import { HubStatusChips } from './HubStatusChips'
import { EMPTY_HUB_FILTERS, hubUrl, type HubRun } from '../../queries/hub'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    className,
  }: {
    children: React.ReactNode
    className?: string
  }) => (
    <a href="/x" className={className}>
      {children}
    </a>
  ),
}))

const run: HubRun = {
  kind: 'pipeline',
  id: 'r1',
  app: 'shop',
  name: 'ci',
  status: 'running',
  duration_ms: 65000,
  stages: [
    {
      key: 'build',
      name: 'build',
      status: 'succeeded',
      duration_ms: 1000,
      cache: { state: 'hit' },
      node: { id: 'n1', why: 'warm cache' },
    },
    {
      key: 'test',
      name: 'test',
      status: 'running',
      duration_ms: 0,
      cache: { state: 'miss' },
    },
  ],
}

describe('hub', () => {
  it('renders a run with progress, cache chips and node', () => {
    renderWithQueryI18n(
      <ul>
        <HubRunRow
          run={run}
          nodes={
            new Map([
              [
                'n1',
                {
                  id: 'n1',
                  name: 'edge',
                  kind: 'node',
                  status: 'ready',
                  slots_used: 0,
                  slots_total: 2,
                  waiting: 0,
                  pressure: 'low',
                },
              ],
            ])
          }
        />
      </ul>,
    )
    expect(screen.getByRole('img', { name: '1 of 2 stages done' })).toBeTruthy()
    expect(screen.getAllByTestId('hub-cache-chip')).toHaveLength(2)
    expect(screen.getByText('Ran on edge')).toBeTruthy()
    expect(screen.getByText('Running')).toBeTruthy()
  })

  it('shows an empty state for no nodes', () => {
    renderWithQueryI18n(<HubNodes nodes={[]} />)
    expect(screen.getByText('No build nodes yet.')).toBeTruthy()
  })

  it('reports filter changes and builds the query', () => {
    const onChange = vi.fn()
    renderWithQueryI18n(
      <HubFilterBar
        filters={EMPTY_HUB_FILTERS}
        apps={['shop']}
        onChange={onChange}
      />,
    )
    fireEvent.change(screen.getByLabelText('Kind'), {
      target: { value: 'deploy' },
    })
    expect(onChange).toHaveBeenCalledWith({
      app: '',
      status: '',
      kind: 'deploy',
    })
    expect(hubUrl({ app: 'shop', status: '', kind: 'deploy' }, 'c1')).toBe(
      '/api/v1/hub?app=shop&kind=deploy&cursor=c1',
    )
  })

  it('shows per-job actions only for pipeline rows, with reasons when refused', () => {
    renderWithQueryI18n(
      <ul>
        <HubRunRow run={run} nodes={new Map()} />
        <HubRunRow
          run={{ ...run, kind: 'deploy', id: 'd1' }}
          nodes={new Map()}
        />
      </ul>,
    )
    const toggles = screen.getAllByRole('button', { name: /Jobs \(2\)/ })
    expect(toggles).toHaveLength(1)
    expect(screen.queryByTestId('hub-job')).toBeNull()
    fireEvent.click(toggles[0] as HTMLElement)
    expect(screen.getAllByTestId('hub-job')).toHaveLength(2)
    // The run is still running: retry is refused with the run view's reason.
    expect(
      screen.getAllByText('Wait for the run to finish before retrying.').length,
    ).toBeGreaterThan(0)
  })

  it('shows status counts and reports a pick', () => {
    const onChange = vi.fn()
    renderWithQueryI18n(
      <HubStatusChips
        value=""
        counts={{ running: 1, succeeded: 3, failed: 0, cancelled: 0, other: 0 }}
        total={4}
        onChange={onChange}
      />,
    )
    expect(screen.queryByText('Failed')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: /Ready/ }))
    expect(onChange).toHaveBeenCalledWith('succeeded')
    expect(
      screen.getByRole('button', { name: /Any/ }).getAttribute('aria-pressed'),
    ).toBe('true')
  })
})
