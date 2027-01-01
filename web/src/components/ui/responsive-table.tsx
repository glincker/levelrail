import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
  type RefObject,
} from 'react'
import { useVirtualizer } from '@tanstack/react-virtual'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  EllipsisGlassIcon,
  SlidersHorizontalGlassIcon,
} from '@thesvg/ui-react'
import { ActionMenu, type ActionMenuItem } from '@/components/kit'
import { Button } from '@/components/ui/button'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  TABLE_NUMERIC,
} from '@/components/ui/table'
import { useMediaQuery } from '@/hooks/useMediaQuery'
import { cn } from '@/lib/utils'
import { loadTablePrefs, saveTablePrefs } from '@/lib/tablePrefs'
import {
  DEFAULT_VIRTUALIZE_OVER,
  cardFields,
  columnClass,
  paddingFor,
  shouldVirtualize,
  splitColumns,
  type ColumnPriority,
} from '@/lib/responsiveTable'

/**
 * Put on a row's primary link. Cards stretch it with an overlay; table rows
 * delegate clicks to it, since Safari ignores a `tr` as a containing block.
 */
export const ROW_LINK_OVERLAY =
  'js-row-link max-md:after:absolute max-md:after:inset-0'

export interface ResponsiveColumn<T> {
  id: string
  header: ReactNode
  cell: (row: T) => ReactNode
  /** 1 always shows, 2 hides below a 42rem container, 3 below a 56rem one, 4 below a 64rem one. */
  priority?: ColumnPriority
  /** Card title below md. Defaults to the first column. */
  primary?: boolean
  /** Tailwind width class for fixed layout, e.g. `w-32`. */
  width?: string
  align?: 'start' | 'end'
  hideInCard?: boolean
  /** Card label when `header` is not a plain string. */
  cardLabel?: string
  ariaSort?: 'ascending' | 'descending'
}

export interface ResponsiveRowProps {
  className?: string
  'aria-current'?: 'true'
  'data-kind'?: string
}

export interface ResponsiveTableProps<T> {
  rows: readonly T[]
  columns: readonly ResponsiveColumn<T>[]
  getRowId: (row: T) => string
  ariaLabel: string
  /** Fixed leading cell (logo tile, checkbox) shown beside the title in cards. */
  leading?: {
    header?: ReactNode
    cell: (row: T) => ReactNode
    width?: string
  }
  /** Row actions collapse into one kebab menu. */
  actions?: (row: T) => ActionMenuItem[]
  actionsLabel?: (row: T) => string
  /** Escape hatch for rows whose actions are not a plain menu. */
  renderActions?: (row: T) => ReactNode
  onRowClick?: (row: T) => void
  getRowProps?: (row: T) => ResponsiveRowProps
  focusRowId?: string
  virtualizeOver?: number
  /** Tailwind max-height class for the scroll area when virtualized. */
  scrollHeightClass?: string
  /** Opt in to sideways scrolling instead of fitting the container. */
  horizontalScroll?: boolean
  estimateRowHeight?: number
  /** Lets the page read or drive the scroll position. */
  scrollRef?: RefObject<HTMLDivElement | null>
  /** Stable id; with it, optional columns get a Columns menu that is remembered. */
  tableId?: string
  className?: string
  /** Edge to edge inside a Card or DataTableCard: no box of its own, rows keep their dividers. */
  flush?: boolean
}

const INTERACTIVE =
  'a,button,input,select,textarea,label,[role=menuitem],[role=checkbox],[role=switch],[role=button]'

function RowActions<T>({
  row,
  actions,
  actionsLabel,
  renderActions,
}: Pick<
  ResponsiveTableProps<T>,
  'actions' | 'actionsLabel' | 'renderActions'
> & { row: T }) {
  if (renderActions) {
    return <span className="relative z-10">{renderActions(row)}</span>
  }
  const items = actions?.(row) ?? []
  if (items.length === 0) return null
  return (
    <span className="relative z-10">
      <ActionMenu
        trigger={
          <Button
            variant="ghost"
            size="icon-sm"
            className="max-md:min-h-11 max-md:min-w-11"
            aria-label={actionsLabel?.(row) ?? 'Row actions'}
          >
            <EllipsisGlassIcon size="1.4em" aria-hidden="true" />
          </Button>
        }
        items={items}
      />
    </span>
  )
}

function ColumnChooser<T>({
  columns,
  choices,
  onToggle,
}: {
  columns: readonly ResponsiveColumn<T>[]
  choices: Record<string, boolean>
  onToggle: (id: string, show: boolean) => void
}) {
  const { t } = useTranslation('common')
  const optional = columns.filter((c) => (c.priority ?? 1) > 1)
  if (optional.length === 0) return null
  const items: ActionMenuItem[] = optional.map((c) => {
    // Without a choice the width default decides; the menu shows the choice or on.
    const shown = choices[c.id] !== false
    return {
      id: c.id,
      label: c.cardLabel ?? (typeof c.header === 'string' ? c.header : c.id),
      icon: shown ? (
        <CheckGlassIcon size="1.1em" aria-hidden="true" />
      ) : (
        <span className="inline-block size-[1.1em]" aria-hidden="true" />
      ),
      onSelect: () => {
        onToggle(c.id, !shown)
      },
    }
  })
  return (
    <div className="hidden justify-end border-b border-border px-2 py-1 md:flex">
      <ActionMenu
        trigger={
          <Button variant="ghost" size="sm" className="h-7 gap-1.5 text-xs">
            <SlidersHorizontalGlassIcon size="1.2em" aria-hidden="true" />
            {t('foundation.table.columns')}
          </Button>
        }
        items={items}
      />
    </div>
  )
}

function useRowActivation<T>(onRowClick: ((row: T) => void) | undefined) {
  return (row: T) =>
    onRowClick
      ? {
          tabIndex: 0,
          onClick: (e: React.MouseEvent<HTMLElement>) => {
            if (!e.currentTarget.contains(e.target as Node)) return
            if ((e.target as HTMLElement).closest(INTERACTIVE)) return
            onRowClick(row)
          },
          onKeyDown: (e: KeyboardEvent<HTMLElement>) => {
            if (e.target !== e.currentTarget) return
            if (e.key === 'Enter' || e.key === ' ') {
              e.preventDefault()
              onRowClick(row)
            }
          },
        }
      : {}
}

// Table rows forward a click on blank cell space to the row's own link, so
// semantics, modifier clicks and router handling stay with the real anchor.
function forwardToRowLink(e: React.MouseEvent<HTMLTableRowElement>) {
  const target = e.target as HTMLElement
  if (!e.currentTarget.contains(target)) return
  if (e.defaultPrevented || target.closest(INTERACTIVE)) return
  const link = e.currentTarget.querySelector<HTMLElement>('.js-row-link')
  if (!link) return
  link.dispatchEvent(
    new MouseEvent('click', {
      bubbles: true,
      cancelable: true,
      button: e.button,
      ctrlKey: e.ctrlKey,
      metaKey: e.metaKey,
      shiftKey: e.shiftKey,
      altKey: e.altKey,
    }),
  )
}

export function ResponsiveTable<T>(props: ResponsiveTableProps<T>) {
  const {
    rows,
    columns,
    getRowId,
    ariaLabel,
    leading,
    onRowClick,
    getRowProps,
    focusRowId,
    virtualizeOver = DEFAULT_VIRTUALIZE_OVER,
    scrollHeightClass = 'max-h-[70vh]',
    horizontalScroll = false,
    estimateRowHeight = 56,
    className,
    flush = false,
    tableId,
  } = props
  const { t } = useTranslation('common')
  const [choices, setChoices] = useState<Record<string, boolean>>(() =>
    tableId ? loadTablePrefs(tableId).columns : {},
  )
  const toggleColumn = useCallback(
    (id: string, show: boolean) => {
      setChoices((prev) => {
        const next = { ...prev, [id]: show }
        if (tableId) {
          saveTablePrefs(tableId, { ...loadTablePrefs(tableId), columns: next })
        }
        return next
      })
    },
    [tableId],
  )
  const tableMode = useMediaQuery('(min-width: 768px)')
  const ownRef = useRef<HTMLDivElement>(null)
  const scrollRef = props.scrollRef ?? ownRef
  const virtual = shouldVirtualize(rows.length, virtualizeOver)
  const virtualizer = useVirtualizer({
    count: virtual ? rows.length : 0,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => estimateRowHeight,
    overscan: 8,
    getItemKey: (i) => {
      const row = rows[i]
      return row === undefined ? i : getRowId(row)
    },
  })
  const activation = useRowActivation(onRowClick)
  const hasActions = Boolean(props.actions ?? props.renderActions)

  useEffect(() => {
    if (!focusRowId) return
    const idx = rows.findIndex((r) => getRowId(r) === focusRowId)
    if (idx < 0) return
    if (virtual) {
      virtualizer.scrollToIndex(idx, { align: 'auto' })
      return
    }
    scrollRef.current
      ?.querySelector(`[data-row-id="${CSS.escape(focusRowId)}"]`)
      ?.scrollIntoView?.({ block: 'nearest' })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [focusRowId])

  const slice = virtual
    ? virtualizer.getVirtualItems().flatMap((v) => {
        const row = rows[v.index]
        return row === undefined ? [] : [{ row, index: v.index }]
      })
    : rows.map((row, index) => ({ row, index }))
  const pad = virtual
    ? paddingFor(virtualizer.getVirtualItems(), virtualizer.getTotalSize())
    : { top: 0, bottom: 0 }
  const { primary } = splitColumns(columns)
  const fields = cardFields(columns)

  // Spacer heights are measured at runtime, so they cannot be Tailwind classes.
  const spacer = (h: number) => ({ height: h })

  const scrollClass = cn(
    '@container/rtable',
    flush
      ? 'bg-transparent'
      : 'rounded-(--glinr-radius-card) bg-card ring-1 ring-foreground/10',
    virtual || horizontalScroll
      ? cn('overflow-auto', scrollHeightClass)
      : 'overflow-x-clip',
    className,
  )

  if (!tableMode) {
    return (
      <div ref={scrollRef} className={scrollClass}>
        <ul aria-label={ariaLabel} className="divide-y divide-border">
          {pad.top > 0 ? (
            <li aria-hidden="true" style={spacer(pad.top)} />
          ) : null}
          {slice.map(({ row, index }) => {
            const id = getRowId(row)
            const rp = getRowProps?.(row)
            return (
              <li
                key={id}
                data-row-id={id}
                data-index={index}
                ref={virtual ? virtualizer.measureElement : undefined}
                aria-current={rp?.['aria-current']}
                data-kind={rp?.['data-kind']}
                className={cn(
                  'relative space-y-2 p-3 transition-colors hover:bg-muted/50 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none focus-visible:ring-inset',
                  onRowClick && 'cursor-pointer',
                  rp?.className,
                )}
                {...activation(row)}
              >
                <div className="flex items-start gap-3">
                  {leading ? leading.cell(row) : null}
                  <div className="min-w-0 flex-1 text-sm font-medium">
                    {primary?.cell(row)}
                  </div>
                  {hasActions ? (
                    <RowActions
                      row={row}
                      actions={props.actions}
                      actionsLabel={props.actionsLabel}
                      renderActions={props.renderActions}
                    />
                  ) : null}
                </div>
                {fields.length > 0 ? (
                  <dl className="grid grid-cols-[minmax(5rem,auto)_minmax(0,1fr)] items-center gap-x-3 gap-y-1.5 text-sm">
                    {fields.map((c) => (
                      <div key={c.id} className="contents">
                        <dt className="text-xs text-muted-foreground">
                          {c.cardLabel ??
                            (typeof c.header === 'string' ? c.header : '')}
                        </dt>
                        <dd className="min-w-0 break-words">{c.cell(row)}</dd>
                      </div>
                    ))}
                  </dl>
                ) : null}
              </li>
            )
          })}
          {pad.bottom > 0 ? (
            <li aria-hidden="true" style={spacer(pad.bottom)} />
          ) : null}
        </ul>
      </div>
    )
  }

  const colSpan = columns.length + (leading ? 1 : 0) + (hasActions ? 1 : 0)
  return (
    <div ref={scrollRef} className={scrollClass}>
      {tableId ? (
        <ColumnChooser
          columns={columns}
          choices={choices}
          onToggle={toggleColumn}
        />
      ) : null}
      <Table
        aria-label={ariaLabel}
        aria-rowcount={virtual ? rows.length + 1 : undefined}
        containerClassName={cn(
          'overflow-visible',
          // The shared header fill is square and page coloured; follow the card.
          !flush &&
            '[&_thead_th]:bg-card [&_thead_th:first-child]:rounded-tl-(--glinr-radius-card) [&_thead_th:last-child]:rounded-tr-(--glinr-radius-card)',
        )}
        className={horizontalScroll ? 'min-w-max' : 'table-fixed'}
      >
        <TableHeader className="sticky top-0 z-10 bg-card shadow-[inset_0_-1px_0_var(--glinr-border)]">
          <TableRow className="hover:bg-transparent">
            {leading ? (
              <TableHead className={cn('w-10 pl-4', leading.width)}>
                {leading.header ?? (
                  <span className="sr-only">
                    {t('foundation.table.select', { defaultValue: 'Select' })}
                  </span>
                )}
              </TableHead>
            ) : null}
            {columns.map((c) => (
              <TableHead
                key={c.id}
                aria-sort={c.ariaSort}
                className={cn(
                  'text-xs font-medium text-muted-foreground',
                  c.align === 'end' && 'text-right',
                  !horizontalScroll && 'whitespace-normal',
                  c.width,
                  columnClass(c.priority, choices[c.id]),
                )}
              >
                {c.header}
              </TableHead>
            ))}
            {hasActions ? (
              <TableHead
                className={
                  props.renderActions
                    ? cn(
                        'whitespace-nowrap pr-4',
                        horizontalScroll ? 'w-px' : 'w-36',
                      )
                    : 'w-12'
                }
              >
                <span className="sr-only">
                  {t('foundation.table.actions', { defaultValue: 'Actions' })}
                </span>
              </TableHead>
            ) : null}
          </TableRow>
        </TableHeader>
        <TableBody>
          {pad.top > 0 ? (
            <tr aria-hidden="true" style={spacer(pad.top)}>
              <td colSpan={colSpan} />
            </tr>
          ) : null}
          {slice.map(({ row, index }) => {
            const id = getRowId(row)
            const rp = getRowProps?.(row)
            return (
              <TableRow
                key={id}
                data-row-id={id}
                data-index={index}
                ref={virtual ? virtualizer.measureElement : undefined}
                aria-current={rp?.['aria-current']}
                data-kind={rp?.['data-kind']}
                className={cn(
                  'focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none focus-visible:ring-inset [&:has(.js-row-link)]:cursor-pointer',
                  onRowClick && 'cursor-pointer',
                  rp?.className,
                )}
                onClick={onRowClick ? undefined : forwardToRowLink}
                {...activation(row)}
              >
                {leading ? (
                  <TableCell className={cn('pl-4 pr-2', leading.width)}>
                    {leading.cell(row)}
                  </TableCell>
                ) : null}
                {columns.map((c) => (
                  <TableCell
                    key={c.id}
                    className={cn(
                      'break-words whitespace-normal',
                      c.align === 'end' && TABLE_NUMERIC,
                      columnClass(c.priority, choices[c.id]),
                    )}
                  >
                    {c.cell(row)}
                  </TableCell>
                ))}
                {hasActions ? (
                  <TableCell
                    className={cn(
                      'text-right',
                      props.renderActions && 'whitespace-nowrap pr-4',
                    )}
                  >
                    <RowActions
                      row={row}
                      actions={props.actions}
                      actionsLabel={props.actionsLabel}
                      renderActions={props.renderActions}
                    />
                  </TableCell>
                ) : null}
              </TableRow>
            )
          })}
          {pad.bottom > 0 ? (
            <tr aria-hidden="true" style={spacer(pad.bottom)}>
              <td colSpan={colSpan} />
            </tr>
          ) : null}
        </TableBody>
      </Table>
    </div>
  )
}
