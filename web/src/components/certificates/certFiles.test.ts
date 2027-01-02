import { describe, expect, it } from 'vitest'
import { sortCertFiles } from './certFiles'
import { oversizedFile, unreadableFile } from '../../test/badFiles'

const PEM = '-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----'
const file = (text: string, name: string) => new File([text], name)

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

  it('splits one file holding the certificate and its key', async () => {
    const key = '-----BEGIN PRIVATE KEY-----\nBBBB\n-----END PRIVATE KEY-----'
    const out = await sortCertFiles([file(`${key}\n${PEM}\n`, 'both.pem')], {})
    expect(out.values).toEqual({ cert: `${PEM}\n`, key: `${key}\n` })
    expect(out.names).toEqual({ cert: 'both.pem', key: 'both.pem' })
  })

  it('reports oversized and unreadable files and keeps the rest', async () => {
    const out = await sortCertFiles(
      [
        oversizedFile('big.pem'),
        unreadableFile('gone.pem'),
        file(PEM, 'a.pem'),
      ],
      {},
    )
    expect(out.names).toEqual({ cert: 'a.pem' })
    expect(out.failed).toEqual([
      { name: 'big.pem', reason: 'tooLarge' },
      { name: 'gone.pem', reason: 'unreadable' },
    ])
  })
})
