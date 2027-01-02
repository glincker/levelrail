import type { ReactNode } from 'react'
import {
  Table,
  TableBody,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { useWindowedRows } from '@/lib/useWindowedRows'

function Spacer({ height, span }: { height: number; span: number }) {
  if (height <= 0) return null
  return (
    <tr aria-hidden="true">
      <td colSpan={span} className="p-0" style={{ height }} />
    </tr>
  )
}

/** A table that renders only the visible rows once the list grows long. */
export function WindowedTable<T>({
  columns,
  rows,
  rowHeight,
  renderRow,
}: {
  columns: string[]
  rows: T[]
  rowHeight?: number
  renderRow: (row: T) => ReactNode
}) {
  const { parentRef, windowed, indices, padTop, padBottom } = useWindowedRows(
    rows.length,
    rowHeight,
  )
  return (
    <Table
      containerRef={parentRef}
      containerClassName={windowed ? 'max-h-[70vh] overflow-y-auto' : undefined}
    >
      <TableHeader>
        <TableRow>
          {columns.map((c) => (
            <TableHead key={c}>{c}</TableHead>
          ))}
        </TableRow>
      </TableHeader>
      <TableBody>
        <Spacer height={padTop} span={columns.length} />
        {indices.map((i) => {
          const row = rows[i]
          return row === undefined ? null : renderRow(row)
        })}
        <Spacer height={padBottom} span={columns.length} />
      </TableBody>
    </Table>
  )
}

// ref: 664bc007d308
