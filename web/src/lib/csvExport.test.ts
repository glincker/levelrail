import { describe, expect, it } from 'vitest'
import { csvCell, tableToRows, toCsv } from './csvExport'

describe('csvExport', () => {
  it('quotes commas, quotes and newlines', () => {
    expect(csvCell('a,b')).toBe('"a,b"')
    expect(csvCell('say "hi"')).toBe('"say ""hi"""')
    expect(csvCell('x\ny')).toBe('"x\ny"')
    expect(csvCell('plain')).toBe('plain')
  })

  it('neutralizes formula starts', () => {
    for (const c of ['=1+1', '+1', '-1', '@SUM(A1)', '\tx']) {
      expect(csvCell(c).startsWith("'")).toBe(true)
    }
    expect(csvCell('=a,b')).toBe(`"'=a,b"`)
  })

  it('joins rows with CRLF', () => {
    expect(
      toCsv([
        ['a', 'b'],
        ['1', '2'],
      ]),
    ).toBe('a,b\r\n1,2\r\n')
  })

  it('reads headers and visible rows, skipping unnamed columns', () => {
    document.body.innerHTML = `<table><thead><tr><th>Name</th><th></th><th>State</th></tr></thead>
      <tbody><tr><td>web</td><td><button>x</button></td><td>up</td></tr>
      <tr hidden><td>no</td><td></td><td>no</td></tr></tbody></table>`
    const t = document.querySelector('table')
    if (!t) throw new Error('missing')
    expect(tableToRows(t)).toEqual([
      ['Name', 'State'],
      ['web', 'up'],
    ])
  })
})
