import { describe, expect, it } from 'vitest'
import { sortCertFiles } from './certFiles'

const PEM = '-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----'
const file = (text: string, name: string) =>
  ({ name, text: () => Promise.resolve(text) }) as File

describe('sortCertFiles', () => {
  it('replaces a certificate slot that holds no PEM', async () => {
    const out = await sortCertFiles([file(PEM, 'good.pem')], { cert: 'junk' })
    expect(out.values).toEqual({ cert: PEM })
  })

  it('keeps a PEM certificate over junk dropped with it', async () => {
    const out = await sortCertFiles(
      [file(PEM, 'leaf.pem'), file('junk', 'notes.txt')],
      {},
    )
    expect(out.names).toEqual({ cert: 'leaf.pem' })
  })
})
