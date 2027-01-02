import { describe, expect, it } from 'vitest'
import { imageChanges, lineDiff } from './lineDiff'

const before = `services:
  web:
    image: nginx:1.25
  db:
    image: "postgres:16"
`
const after = before.replace('nginx:1.25', 'nginx:1.27')

describe('lineDiff', () => {
  it('lists the removed and added lines of one image change', () => {
    expect(lineDiff(before, after)).toEqual([
      { type: 'removed', text: '    image: nginx:1.25' },
      { type: 'added', text: '    image: nginx:1.27' },
    ])
    expect(imageChanges(before, after)).toEqual([
      { service: 'web', from: 'nginx:1.25', to: 'nginx:1.27' },
    ])
  })

  it('reads only the image key of the service itself, quoted or not', () => {
    const file = (tag: string) => `"services":
  web:
    "image": "nginx:${tag}"
    labels:
      image: not-an-image
    volumes:
      - type: bind
        source: ./a
        target: /a
    x-meta:
      image: also-not
`
    expect(imageChanges(file('1.25'), file('1.27'))).toEqual([
      { service: 'web', from: 'nginx:1.25', to: 'nginx:1.27' },
    ])
  })

  it('trims shared lines and gives up on a region too large to compare', () => {
    const shared = Array.from({ length: 10_000 }, (_, i) => `k${i}: v`)
    const file = (middle: string[]) =>
      [...shared, ...middle, ...shared].join('\n')
    expect(lineDiff(file(['a']), file(['b']))).toEqual([
      { type: 'removed', text: 'a' },
      { type: 'added', text: 'b' },
    ])
    const many = (p: string) => shared.map((line) => p + line)
    expect(lineDiff(file(many('x')), file(many('y')))).toBeNull()
  })

  it('reports nothing for identical files', () => {
    expect(lineDiff(before, before)).toEqual([])
    expect(imageChanges(before, before)).toEqual([])
  })
})
