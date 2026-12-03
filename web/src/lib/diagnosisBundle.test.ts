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
