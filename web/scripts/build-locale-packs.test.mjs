import { createHash } from 'node:crypto'
import {
  mkdtempSync,
  readdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from 'node:fs'
import { tmpdir } from 'node:os'
import path from 'node:path'
import { afterAll, describe, expect, it } from 'vitest'
import { buildPacks } from './build-locale-packs.mjs'

const dirs = []
const tmp = () => {
  const d = mkdtempSync(path.join(tmpdir(), 'packs-'))
  dirs.push(d)
  return d
}
afterAll(() => dirs.forEach((d) => rmSync(d, { recursive: true, force: true })))

function decode(buf) {
  const doc = JSON.parse(buf.toString('utf8'))
  return {
    manifest: Buffer.from(doc.manifest, 'base64'),
    files: Object.fromEntries(
      Object.entries(doc.files).map(([k, v]) => [k, Buffer.from(v, 'base64')]),
    ),
  }
}

const read = (dir) =>
  Object.fromEntries(
    readdirSync(dir).map((f) => [f, readFileSync(path.join(dir, f))]),
  )

describe('build-locale-packs', () => {
  const opts = { version: '1.2.3', locales: ['de', 'ru'] }
  const a = tmp()
  const built = buildPacks({ ...opts, outDir: a })

  it('builds a pack per requested locale', () => {
    expect(built.map((b) => b.id)).toEqual(['lang-de', 'lang-ru'])
  })

  it('manifest hashes and sizes match the packed bytes', () => {
    for (const b of built) {
      const raw = readFileSync(path.join(a, `${b.base}.pack.json`))
      const { manifest: packed, files } = decode(raw)
      const manifest = readFileSync(path.join(a, `${b.base}.addon.yaml`))
      expect(packed.equals(manifest)).toBe(true)
      expect(Object.keys(files).length).toBe(b.files)
      const sum = readFileSync(path.join(a, `${b.base}.pack.sha256`), 'utf8')
      expect(sum.split(' ')[0]).toBe(
        createHash('sha256').update(raw).digest('hex'),
      )
      const rows = [
        ...manifest
          .toString()
          .matchAll(/path: (\S+), sha256: "([0-9a-f]{64})", size: (\d+)/g),
      ]
      expect(rows.length).toBe(b.files)
      expect(rows.map((r) => r[1])).toEqual(rows.map((r) => r[1]).sort())
      for (const [, p, sha, size] of rows) {
        expect(createHash('sha256').update(files[p]).digest('hex')).toBe(sha)
        expect(files[p].length).toBe(Number(size))
      }
    }
  })

  it('skips namespaces baselined as missing', () => {
    const baselineDir = tmp()
    writeFileSync(
      path.join(baselineDir, 'de.json'),
      JSON.stringify({ missing: ['deployDetail:any.key'] }),
    )
    const out = tmp()
    buildPacks({ ...opts, baselineDir, outDir: out })
    const manifest = readFileSync(path.join(out, 'lang-de-1.2.3.addon.yaml'))
    expect(manifest.toString('utf8')).not.toContain('path: deployDetail.json')
    expect(manifest.toString('utf8')).toContain('path: ')
  })

  it('is byte-identical on a second run', () => {
    const b = tmp()
    buildPacks({ ...opts, outDir: b })
    const [x, y] = [read(a), read(b)]
    expect(Object.keys(y)).toEqual(Object.keys(x))
    for (const k of Object.keys(x)) expect(y[k].equals(x[k])).toBe(true)
  })
})
