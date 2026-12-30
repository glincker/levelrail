import { describe, expect, it } from 'vitest'
import { exportPasteHasSeveral, parseExportPaste } from './exportPaste'

describe('parseExportPaste', () => {
  it('reads OTLP variables and decodes headers', () => {
    expect(
      parseExportPaste(
        'OTEL_EXPORTER_OTLP_HEADERS="Authorization=Basic%20abc,x-team=a"\nOTEL_EXPORTER_OTLP_ENDPOINT=https://otel.example.com:4318',
      ),
    ).toEqual({
      type: 'otlp',
      signal: null,
      endpoint: 'https://otel.example.com:4318',
      headers: 'Authorization: Basic abc\nx-team: a',
    })
  })

  it('reads a remote_write block', () => {
    expect(
      parseExportPaste(
        'remote_write:\n  - url: https://p.example.com/api/v1/write\n    basic_auth:\n      username: "12"\n      password: s3cr3t',
      ),
    ).toMatchObject({ username: '12', password: 's3cr3t' })
  })

  it.each([
    '',
    'hello',
    'url: https://x',
    'OTEL_EXPORTER_OTLP_ENDPOINT=ftp://x',
  ])('refuses %j', (text) => {
    expect(parseExportPaste(text)).toBeNull()
  })

  it('refuses several destinations', () => {
    const text = 'remote_write:\n- url: https://a\n- url: https://b'
    expect(parseExportPaste(text)).toBeNull()
    expect(exportPasteHasSeveral(text)).toBe(true)
  })
})
