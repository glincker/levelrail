import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { fireEvent, screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { CLOUDFLARE_TABS } from './tabRegistry'
import { TabStrip } from './TabStrip'

const tabs = CLOUDFLARE_TABS.filter((x) => !x.rootOnly)

describe('TabStrip', () => {
  it('derives the active group and row from the tab id only', () => {
    renderWithQueryI18n(
      <TabStrip tabs={tabs} active="activity" onSelect={() => {}} />,
    )
    expect(screen.getByRole('tab', { name: 'Audit' })).toHaveAttribute(
      'aria-selected',
      'true',
    )
    expect(screen.getByRole('tab', { name: 'Activity' })).toHaveAttribute(
      'aria-selected',
      'true',
    )
    expect(screen.queryByRole('tab', { name: 'Certificates' })).toBeNull()
    expect(screen.getAllByRole('tablist')).toHaveLength(2)
  })

  it('overview has no second row', () => {
    renderWithQueryI18n(
      <TabStrip tabs={tabs} active="overview" onSelect={() => {}} />,
    )
    expect(screen.getAllByRole('tablist')).toHaveLength(1)
  })

  it('a group click goes to its first tab, then remembers the last one', () => {
    const onSelect = vi.fn()
    function Harness() {
      const [active, setActive] = useState('overview')
      return (
        <TabStrip
          tabs={tabs}
          active={active}
          onSelect={(id) => {
            onSelect(id)
            setActive(id)
          }}
        />
      )
    }
    renderWithQueryI18n(<Harness />)
    fireEvent.click(screen.getByRole('tab', { name: 'Network' }))
    expect(onSelect).toHaveBeenLastCalledWith('dns')
    fireEvent.click(screen.getByRole('tab', { name: 'Tunnels' }))
    fireEvent.click(screen.getByRole('tab', { name: 'Audit' }))
    expect(onSelect).toHaveBeenLastCalledWith('drift')
    fireEvent.click(screen.getByRole('tab', { name: 'Network' }))
    expect(onSelect).toHaveBeenLastCalledWith('tunnels')
  })

  it('arrow, Home and End move inside a row', () => {
    const onSelect = vi.fn()
    renderWithQueryI18n(
      <TabStrip tabs={tabs} active="dns" onSelect={onSelect} />,
    )
    const rows = screen.getAllByRole('tablist')
    fireEvent.keyDown(rows[1]!, { key: 'ArrowRight' })
    expect(onSelect).toHaveBeenLastCalledWith('zones')
    fireEvent.keyDown(rows[1]!, { key: 'End' })
    expect(onSelect).toHaveBeenLastCalledWith('certificates')
    fireEvent.keyDown(rows[0]!, { key: 'ArrowRight' })
    expect(onSelect).toHaveBeenLastCalledWith('workers')
    expect(screen.getByRole('tab', { name: 'DNS' })).toHaveAttribute(
      'tabindex',
      '0',
    )
    expect(screen.getByRole('tab', { name: 'Zones' })).toHaveAttribute(
      'tabindex',
      '-1',
    )
  })

  it('rolls drift up to the Audit pill and tab', () => {
    renderWithQueryI18n(
      <TabStrip
        tabs={tabs}
        active="activity"
        onSelect={() => {}}
        badges={{ drift: 3 }}
      />,
    )
    expect(screen.getByRole('tab', { name: /Audit/ })).toHaveTextContent('3')
    expect(screen.getByRole('tab', { name: /Drift/ })).toHaveTextContent('3')
  })

  it('reads an object shaped badge as its total instead of crashing', () => {
    const shaped: unknown = { total: 4, by_kind: { dns: 4 } }
    renderWithQueryI18n(
      <TabStrip
        tabs={tabs}
        active="activity"
        onSelect={() => {}}
        badges={{ drift: shaped as number }}
      />,
    )
    expect(screen.getByRole('tab', { name: /Drift/ })).toHaveTextContent('4')
    expect(screen.getByRole('tab', { name: /Audit/ })).toHaveTextContent('4')
  })
})
