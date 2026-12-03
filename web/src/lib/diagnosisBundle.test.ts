import { describe, expect, it } from 'vitest'
import { buildDiagnosisBundle, redactText } from './diagnosisBundle'

// Built at runtime so no secret shaped literal lives in the repo.
const fake = ['s3cr3t', 'Value', '99'].join('')

describe('redactText', () => {
  it.each([
    `DATABASE_URL=postgres://u:${fake}@db:5432/x`,
    `connect to redis://:${fake}@cache:6379`,
    `Authorization: Bearer ${fake}`,
    `bearer ${fake}`,
    `{"password": "${fake}"}`,
    `api_key: ${fake}`,
    `docker login --password ${fake}`,
    `MY_FLAG="${fake} with space"`,
    `token ${'gh' + 'p_'}${fake}`,
    `-----BEGIN RSA PRIVATE KEY-----\n${fake}\n-----END RSA PRIVATE KEY-----`,
    `key ${fake}${fake}${fake}`,
  ])('hides the value in %s', (input) => {
    expect(redactText(input)).not.toContain(fake)
  })

  it('keeps ordinary errors and image digests readable', () => {
    const text = `npm ERR! missing script: build sha256:${'ab12'.repeat(16)}`
    expect(redactText(text)).toBe(text)
  })
})

// Shaped like key material but generated, never a real secret.
const body = 'Qk9HVVMrZmFrZS9rZXk0'.repeat(3) + 'Ab1+'
const awsShaped = ['wJalrXUtnFEMI', 'K7MDENG', 'bPxRfiCYFAKEKEY99'].join('/')
const hex = 'a1b2c3d4'.repeat(5)
const marker = (edge: string, kind: string) => `-----${edge} ${kind}-----`

describe('redactText secret shapes', () => {
  it.each([
    [
      `${marker('BEGIN', 'PGP PRIVATE KEY BLOCK')}\nVersion: x\n\n${body}`,
      body,
    ],
    [`Zm9v${fake}Zm9v\n${marker('END', 'RSA PRIVATE KEY')}`, fake],
    [`build: ${body}\nbuild: ${body}`, body],
    [`key is ${awsShaped}`, awsShaped],
    [`session ${hex}`, hex],
    [`  DATABASE_HOST: ${fake}`, fake],
    [`DB_PASS=${fake}`, fake],
    [`{"pass": "${fake}"}`, fake],
    [`signing_key: ${fake}`, fake],
    [`postgres://u:a@${fake}@db:5432/x`, fake],
    [`postgres://u:ab/${fake}@db:5432/x`, fake],
  ])('hides the secret in %s', (input, secret) => {
    expect(redactText(input)).not.toContain(secret)
  })

  it.each([
    '--- PASS: TestThing (0.00s)',
    'tests_passed: 12',
    'ERR_MODULE_NOT_FOUND: Cannot find module',
    'GET http://localhost:3000/@vite/client 200',
    'at /home/runner/work/MyProject2/src/components/AppShell',
    `pulling img@sha256:${'ab12'.repeat(16)}`,
    'commit 1a2b3c4 built in 12s',
  ])('keeps %s', (line) => {
    expect(redactText(line)).toBe(line)
  })

  it('does not swallow the log after a quoted key marker', () => {
    const text = `expected ${marker('BEGIN', 'PRIVATE KEY')}\nerror: no start line`
    expect(redactText(text)).toContain('error: no start line')
  })
})

describe('buildDiagnosisBundle', () => {
  it('redacts log text and never includes fix values', () => {
    const out = buildDiagnosisBundle({
      appName: 'web',
      deployId: 'dep_1',
      diagnosis: {
        explanation: 'Build failed.',
        suggestion: 'Add a script.',
        confidence: 'high',
        matched_signals: [{ source: 'log', excerpt: '```\nKEY=' + fake }],
        causes: [
          {
            code: 'x',
            title: 'Missing variable',
            explanation: '',
            confidence: 'high',
            evidence: [],
            fixes: [
              {
                n: 1,
                label: 'set it',
                kind: 'patch',
                changes: [{ field: 'env.KEY', from: fake, to: fake }],
              },
            ],
          },
        ],
      },
    })
    expect(out).toContain('Missing variable')
    expect(out).toContain('untrusted')
    expect(out).not.toContain(fake)
    expect(out.match(/```/g)).toHaveLength(2)
  })
})
