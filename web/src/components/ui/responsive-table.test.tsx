import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ROW_LINK_OVERLAY, ResponsiveTable } from './responsive-table'
import { stubLayoutSize } from '../../test/layoutSize'

interface Row {
  id: string
  name: string
}

const rows: Row[] = [
  { id: 'a', name: 'alpha' },
  { id: 'b', name: 'bravo' },
  { id: 'c', name: 'charlie' },
]

function setup(onOpen: (id: string) => void, onToggle: () => void) {
  return render(
    <ResponsiveTable
      rows={rows}
      getRowId={(r) => r.id}
      ariaLabel="things"
      leading={{
        cell: (r) => (
          <input
            type="checkbox"
            aria-label={`select ${r.name}`}
            onChange={onToggle}
          />
        ),
      }}
      columns={[
        {
          id: 'name',
          header: 'Name',
          primary: true,
          cell: (r) => (
            <a
              href={`/x/${r.id}`}
              className={ROW_LINK_OVERLAY}
              onClick={(e) => {
                e.preventDefault()
                onOpen(r.id)
              }}
            >
              {r.name}
            </a>
          ),
        },
        { id: 'meta', header: 'Meta', cell: (r) => <span>{r.id}-meta</span> },
      ]}
    />,
  )
}

describe('ResponsiveTable row links', () => {
  it('opens the clicked row, not the last one, when a plain cell is clicked', () => {
    const onOpen = vi.fn()
    setup(onOpen, vi.fn())
    fireEvent.click(screen.getByText('a-meta'))
    expect(onOpen).toHaveBeenCalledTimes(1)
    expect(onOpen).toHaveBeenCalledWith('a')
  })

  it('does not double fire when the link itself is clicked', () => {
    const onOpen = vi.fn()
    setup(onOpen, vi.fn())
    fireEvent.click(screen.getByText('bravo'))
    expect(onOpen).toHaveBeenCalledTimes(1)
    expect(onOpen).toHaveBeenCalledWith('b')
  })

  it('ignores clicks on controls inside the row', () => {
    const onOpen = vi.fn()
    const onToggle = vi.fn()
    setup(onOpen, onToggle)
    fireEvent.click(screen.getByLabelText('select charlie'))
    expect(onToggle).toHaveBeenCalledTimes(1)
    expect(onOpen).not.toHaveBeenCalled()
  })

  it('does not hang an absolute overlay off a table row', () => {
    setup(vi.fn(), vi.fn())
    for (const tr of document.querySelectorAll('tbody tr')) {
      expect(tr.className).not.toMatch(/(^|\s)relative(\s|$)/)
    }
    for (const a of screen.getAllByRole('link')) {
      expect(a.className).not.toMatch(/(^|\s)after:absolute/)
    }
  })
})

describe('ResponsiveTable windowing', () => {
  it('keeps the rendered rows bounded for 5000 rows and exposes the full count', () => {
    const restore = stubLayoutSize(1000, 600)
    const many: Row[] = Array.from({ length: 5000 }, (_, i) => ({
      id: `r${i}`,
      name: `row ${i}`,
    }))
    const { container } = render(
      <ResponsiveTable
        rows={many}
        getRowId={(r) => r.id}
        ariaLabel="things"
        columns={[
          { id: 'name', header: 'Name', primary: true, cell: (r) => r.name },
        ]}
      />,
    )
    const rendered = container.querySelectorAll('[data-row-id]').length
    restore()
    expect(rendered).toBeGreaterThan(0)
    expect(rendered).toBeLessThan(30)
    expect(
      container.querySelector('[aria-rowcount]')?.getAttribute('aria-rowcount'),
    ).toBe('5001')
  })
})

describe('ResponsiveTable edge', () => {
  const mount = (flush: boolean) =>
    render(
      <ResponsiveTable
        rows={rows}
        getRowId={(r) => r.id}
        ariaLabel="edge"
        columns={[{ id: 'n', header: 'Name', cell: (r) => r.name }]}
        flush={flush}
      />,
    )

  it('flush drops the ring and card background, default keeps them', () => {
    const flush = mount(true)
    const flushBox = flush.container.firstElementChild
    expect(flushBox?.className).not.toContain('ring-1')
    expect(flushBox?.className).not.toContain('bg-card')
    flush.unmount()
    const boxed = mount(false)
    const box = boxed.container.firstElementChild
    expect(box?.className).toContain('ring-1')
    expect(box?.className).toContain('bg-card')
  })
})

describe('ResponsiveTable headers', () => {
  const column = {
    id: 'long',
    header: 'A long column header',
    cell: (r: Row) => r.name,
  }

  it('wraps in a fixed table so a long header is not cut off', () => {
    const restore = stubLayoutSize(1000, 600)
    render(
      <ResponsiveTable
        rows={rows}
        getRowId={(r) => r.id}
        ariaLabel="fixed"
        columns={[column]}
      />,
    )
    expect(
      screen.getByRole('columnheader', { name: column.header }).className,
    ).toContain('whitespace-normal')
    restore()
  })

  it('stays on one line when the table scrolls sideways', () => {
    const restore = stubLayoutSize(1000, 600)
    render(
      <ResponsiveTable
        horizontalScroll
        rows={rows}
        getRowId={(r) => r.id}
        ariaLabel="scrolling"
        columns={[column]}
      />,
    )
    expect(
      screen.getByRole('columnheader', { name: column.header }).className,
    ).not.toContain('whitespace-normal')
    restore()
  })
})
