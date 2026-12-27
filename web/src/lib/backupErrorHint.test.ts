import { describe, expect, it } from 'vitest'
import { backupErrorHint } from './backupErrorHint'

describe('backupErrorHint', () => {
  it.each([
    ['api error InvalidAccessKeyId: unknown key', 'credentials'],
    ['StatusCode: 403, api error SignatureDoesNotMatch', 'credentials'],
    ['ssh: handshake failed: ssh: unable to authenticate', 'credentials'],
    ['api error NoSuchBucket: The bucket does not exist', 'bucket'],
    ['StatusCode: 403, api error AccessDenied: Access Denied', 'denied'],
    ['write /data/x: no space left on device', 'disk'],
    ['backup: local backup skipped, only 12 MB free at "/x"', 'disk'],
    ['dial tcp: lookup s3.example.com: no such host', 'unreachable'],
  ])('classifies %s', (error, hint) => {
    expect(backupErrorHint(error)).toBe(hint)
  })

  it.each([
    "ERROR 1045 (28000): Access denied for user 'root'@'localhost'",
    'psql: could not connect to server: Connection refused',
    'exit status 1',
  ])('leaves %s alone', (error) => {
    expect(backupErrorHint(error)).toBeNull()
  })
})
