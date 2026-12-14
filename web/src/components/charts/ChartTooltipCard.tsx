export interface TooltipRow {
  key: string
  name: string
  color: string
  value: string
}

// An SVG fill takes a CSS variable without an inline style.
export function Swatch({ color }: Readonly<{ color: string }>) {
  return (
    <svg aria-hidden="true" viewBox="0 0 8 8" className="size-2 shrink-0">
      <circle cx="4" cy="4" r="4" fill={color} />
    </svg>
  )
}

// Themed surface shared by every chart; swatch, name and a right aligned value per row.
export function ChartTooltipCard({
  title,
  rows,
}: Readonly<{ title: string; rows: TooltipRow[] }>) {
  return (
    <div className="min-w-40 rounded-md border border-border bg-popover px-2.5 py-2 text-xs text-popover-foreground shadow-lg">
      <p className="mb-1.5 font-medium text-muted-foreground">{title}</p>
      <ul className="grid gap-1">
        {rows.map((r) => (
          <li key={r.key} className="flex items-center gap-2">
            <Swatch color={r.color} />
            <span className="flex-1">{r.name}</span>
            <span className="font-medium tabular-nums">{r.value}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}
