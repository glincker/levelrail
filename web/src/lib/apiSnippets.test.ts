import { describe, expect, it } from 'vitest'
import {
  ciDeploySnippet,
  curlForRequest,
  listAppsSnippets,
} from './apiSnippets'

const BASE = 'https://cp.example.com'

describe('listAppsSnippets', () => {
  it('points every client at the server and never inlines a token', () => {
    const snippets = listAppsSnippets(BASE)
    expect(snippets.map((s) => s.id)).toEqual(['curl', 'cli', 'python', 'go'])
    for (const s of snippets) {
      expect(s.code).not.toContain('levelrail_sk_')
      if (s.id !== 'cli') expect(s.code).toContain('LEVELRAIL_TOKEN')
      expect(s.code).toContain(BASE)
    }
  })
})

describe('ciDeploySnippet', () => {
  it.each(['deploy', 'root'] as const)(
    'gives a %s token a waited deploy without the token',
    (ability) => {
      const code = ciDeploySnippet(BASE, [ability])
      expect(code).toContain(`LEVELRAIL_API_URL='${BASE}'`)
      expect(code).toContain('LEVELRAIL_TOKEN')
      expect(code).toContain('--image "$DEPLOY_IMAGE" --wait')
      expect(code).not.toContain('levelrail_sk_')
      expect(code).not.toContain('LEVELRAIL_TOKEN=')
    },
  )

  it('offers nothing to a token that cannot deploy', () => {
    expect(ciDeploySnippet(BASE, ['read', 'write'])).toBeNull()
  })
})

describe('curlForRequest', () => {
  it('omits the method and body for a GET', () => {
    const out = curlForRequest('GET', `${BASE}/api/v1/apps`)
    expect(out).not.toContain('-X')
    expect(out).not.toContain('-d ')
    expect(out).toContain(`${BASE}/api/v1/apps`)
  })

  it('sends a JSON body and escapes single quotes in it', () => {
    const out = curlForRequest('POST', `${BASE}/api/v1/apps`, `{"a":"it's"}`)
    expect(out).toContain('curl -X POST')
    expect(out).toContain('Content-Type: application/json')
    expect(out).toContain(`it'\\''s`)
  })
})
