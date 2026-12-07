// Formula injection guard: spreadsheets run cells that start with these.
const FORMULA_START = /^[=+\-@\t\r]/

export function csvCell(v: string): string {
  const safe = FORMULA_START.test(v) ? `'${v}` : v
  return /[",\r\n]/.test(safe) ? `"${safe.replace(/"/g, '""')}"` : safe
}

export function toCsv(rows: string[][]): string {
  return rows.map((r) => r.map(csvCell).join(',')).join('\r\n') + '\r\n'
}

const clean = (s: string | null): string =>
  (s ?? '').replace(/\s+/g, ' ').trim()

// Reads what is on screen, so the file matches the active filters and headers.
export function tableToRows(table: HTMLTableElement): string[][] {
  const head = Array.from(table.querySelectorAll('thead th'))
  const keep = head.map((th) => clean(th.textContent) !== '')
  const header = head.map((th) => clean(th.textContent)).filter((h) => h)
  const body = Array.from(table.querySelectorAll('tbody tr'))
    .filter((tr) => !tr.hasAttribute('hidden') && !tr.closest('[hidden]'))
    .map((tr) =>
      Array.from(tr.children)
        .filter((_, i) => keep[i] ?? true)
        .map((td) => clean(td.textContent)),
    )
  return [header, ...body]
}

export function saveCsvText(filename: string, csv: string): void {
  const url = URL.createObjectURL(new Blob([csv], { type: 'text/csv' }))
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  URL.revokeObjectURL(url)
}

export function downloadCsv(filename: string, rows: string[][]): void {
  saveCsvText(filename, toCsv(rows))
}

// ref: 1234ceabcedd
