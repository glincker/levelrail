import { describe, expect, it } from 'vitest'
import { parseStoragePaste, planStoragePaste } from './storagePaste'
import { parseBucketUrl } from './targetPresets'
import type { StorageProvider } from '../../types/storage'

describe('parseBucketUrl', () => {
  it.each([
    ['s3://logs/nightly', 'aws', '', 'logs', ''],
    [
      'https://logs.s3.eu-west-1.amazonaws.com/a',
      'aws',
      '',
      'logs',
      'eu-west-1',
    ],
    ['s3.amazonaws.com/logs', 'aws', '', 'logs', ''],
    [
      'https://acc.r2.cloudflarestorage.com/logs',
      'r2',
      'https://acc.r2.cloudflarestorage.com',
      'logs',
      'auto',
    ],
    [
      'https://s3.us-west-004.backblazeb2.com/logs',
      'b2',
      'https://s3.us-west-004.backblazeb2.com',
      'logs',
      'us-west-004',
    ],
    [
      'https://logs.nyc3.cdn.digitaloceanspaces.com',
      'spaces',
      'https://nyc3.digitaloceanspaces.com',
      'logs',
      'nyc3',
    ],
    [
      'http://minio.lan:9000/logs',
      'minio',
      'http://minio.lan:9000',
      'logs',
      '',
    ],
  ])('splits %s', (text, preset, endpoint, bucket, region) => {
    expect(parseBucketUrl(text)).toMatchObject({
      preset,
      endpoint,
      bucket,
      region,
    })
  })

  it.each([
    '',
    'logs',
    'https://s3.example.com/logs',
    'https://s3.amazonaws.com.evil.test/logs',
    'https://key:secret@logs.s3.amazonaws.com',
    'ftp://logs.s3.amazonaws.com',
    'https://s3.amazonaws.com/a',
    's3://',
    'two words',
  ])('refuses %j', (text) => {
    expect(parseBucketUrl(text)).toBeNull()
  })
})

const base = {
  path_style: true,
  needs_account_id: false,
  needs_region: false,
  needs_endpoint: false,
}
const providers: StorageProvider[] = [
  { ...base, id: 'aws', label: 'AWS' },
  { ...base, id: 'r2', label: 'R2', needs_account_id: true },
]

describe('storage paste', () => {
  it('reads a snippet in any order and picks R2 from the endpoint', () => {
    const paste = parseStoragePaste(
      'export AWS_ENDPOINT_URL_S3=https://acc.r2.cloudflarestorage.com\n[default]\naws_secret_access_key = s3cr3t\nAWS_ACCESS_KEY_ID=AKID\n',
    )
    expect(paste && planStoragePaste(paste, providers)).toEqual({
      preset: 'r2',
      values: {
        accessKeyId: 'AKID',
        secretAccessKey: 's3cr3t',
        region: 'auto',
        endpoint: '',
        accountId: 'acc',
      },
    })
  })

  it('refuses a provider the server does not offer', () => {
    const paste = parseStoragePaste('https://s3.us-east-1.wasabisys.com/logs')
    expect(paste && planStoragePaste(paste, providers)).toBeNull()
  })

  it.each(['', 'hello world', 'REGION=x', '=====', 'https://example.com'])(
    'refuses %j',
    (text) => {
      expect(parseStoragePaste(text)).toBeNull()
    },
  )
})
