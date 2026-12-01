import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { DataListRow } from './data-list-row'
import { HealthRow } from './health-row'
import { InfoTip } from './info-tip'
import { InlineDisclosure } from './inline-disclosure'
import { SectionCard } from './section-card'
import { SegmentedControl } from './segmented-control'
import { StatTile } from './stat-tile'
import { Tabs, TabsList, TabsTrigger } from './tabs'

afterEach(() => {
  cleanup()
  window.sessionStorage.clear()
})

describe('InlineDisclosure', () => {
  it('toggles aria-expanded, links the panel and persists in sessionStorage', () => {
    render(
      <InlineDisclosure summary="Details" persistKey="t1">
        <p>Body</p>
      </InlineDisclosure>,
    )
    const btn = screen.getByRole('button', { name: 'Details' })
    expect(btn).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(btn)
    expect(btn).toHaveAttribute('aria-expanded', 'true')
    expect(
      document.getElementById(btn.getAttribute('aria-controls')!),
    ).toContainElement(screen.getByText('Body'))
    expect(window.sessionStorage.getItem('glinr-disclosure:t1')).toBe('1')
  })
})

describe('SectionCard', () => {
  it('names the region by its title and collapses when asked', () => {
    render(
      <SectionCard
        title="Firewall"
        description="Rules"
        collapsible
        toggleLabel="Toggle"
      >
        <p>Content</p>
      </SectionCard>,
    )
    expect(screen.getByRole('region', { name: 'Firewall' })).toBeInTheDocument()
    const toggle = screen.getByRole('button', { name: 'Toggle' })
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
  })
})

describe('StatTile, DataListRow, HealthRow', () => {
  it('StatTile shows value, label and a state word', () => {
    render(
      <StatTile value="12" label="Apps" state="warn" stateText="Degraded" />,
    )
    expect(screen.getByText('12')).toBeInTheDocument()
    expect(screen.getByText('Degraded')).toBeInTheDocument()
  })

  it('DataListRow keeps actions in the menu slot', () => {
    render(
      <ul>
        <DataListRow
          title="Token"
          subtitle="read"
          menu={<button>Delete</button>}
        />
      </ul>,
    )
    expect(screen.getByRole('listitem')).toContainElement(
      screen.getByRole('button', { name: 'Delete' }),
    )
  })

  it('HealthRow exposes the state as text, not only the LED', () => {
    render(
      <ul>
        <HealthRow
          state="fault"
          stateText="Failing"
          title="DNS"
          reason="No record"
        />
      </ul>,
    )
    expect(screen.getByRole('listitem')).toHaveTextContent('DNS: Failing')
    expect(screen.getByRole('listitem')).toHaveAttribute('data-state', 'fault')
  })
})

describe('icon props', () => {
  it('TabsTrigger renders a decorative icon next to the label', () => {
    render(
      <Tabs defaultValue="a">
        <TabsList>
          <TabsTrigger value="a" icon={<svg data-testid="ic" />}>
            Alpha
          </TabsTrigger>
        </TabsList>
      </Tabs>,
    )
    expect(screen.getByRole('tab', { name: 'Alpha' })).toContainElement(
      screen.getByTestId('ic'),
    )
  })

  it('SegmentedControl renders option icons and keeps radio names', () => {
    render(
      <SegmentedControl
        aria-label="Mode"
        value="a"
        onValueChange={() => {}}
        options={[
          { value: 'a', label: 'Alpha', icon: <svg data-testid="ic" /> },
          { value: 'b', label: 'Beta' },
        ]}
      />,
    )
    expect(screen.getByRole('radio', { name: 'Alpha' })).toBeChecked()
    expect(screen.getByTestId('ic')).toBeInTheDocument()
  })
})

describe('InfoTip', () => {
  it('exposes a labelled, focusable trigger', () => {
    render(<InfoTip label="About limits">Long text</InfoTip>)
    const btn = screen.getByRole('button', { name: 'About limits' })
    btn.focus()
    expect(btn).toHaveFocus()
  })
})
