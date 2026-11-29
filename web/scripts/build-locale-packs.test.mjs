import { createHash } from 'node:crypto'
import { mkdtempSync, readdirSync, readFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import path from 'node:path'
import { gunzipSync } from 'node:zlib'
import { afterAll, describe, expect, it } from 'vitest'
import { buildPacks } from './build-locale-packs.mjs'

const dirs = []
const tmp = () => {
  const d = mkdtempSync(path.join(tmpdir(), 'packs-'))
  dirs.push(d)
  return d
}
afterAll(() => dirs.forEach((d) => rmSync(d, { recursive: true, force: true })))

function untar(buf) {
  const out = {}
  for (let off = 0; off + 512 <= buf.length;) {
    const name = buf.toString('latin1', off, off + 100).replace(/\0.*$/s, '')
    if (!name) break
    const size = parseInt(buf.toString('latin1', off + 124, off + 135), 8)
    out[name] = buf.subarray(off + 512, off + 512 + size)
    off += 512 + Math.ceil(size / 512) * 512
  }
  return out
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
      const tgz = readFileSync(path.join(a, `${b.base}.tgz`))
      const files = untar(gunzipSync(tgz))
      const manifest = readFileSync(path.join(a, `${b.base}.addon.yaml`))
      expect(files['addon.yaml'].equals(manifest)).toBe(true)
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
    const manifest = readFileSync(
      path.join(a, 'lang-de-1.2.3.addon.yaml'),
      'utf8',
    )
    expect(manifest).not.toContain('path: deployDetail.json')
  })

  it('is byte-identical on a second run', () => {
    const b = tmp()
    buildPacks({ ...opts, outDir: b })
    const [x, y] = [read(a), read(b)]
    expect(Object.keys(y)).toEqual(Object.keys(x))
    for (const k of Object.keys(x)) expect(y[k].equals(x[k])).toBe(true)
  })
})
