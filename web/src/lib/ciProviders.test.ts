import { describe, expect, it } from 'vitest'
import { jobSnippet } from './ciProviders'

describe('jobSnippet', () => {
  it.each(['gitlab', 'circleci'] as const)(
    'gives a %s job that runs as copied',
    (provider) => {
      const { code } = jobSnippet(provider, 'web', 'https://cp.example.com')
      expect(code).toContain('sh install-cli.sh')
      expect(code).toContain('LEVELRAIL_API_URL: https://cp.example.com')
      expect(code).toMatch(/DEPLOY_IMAGE[:=]/)
      expect(code).toContain('apps deploy web --image "$DEPLOY_IMAGE"')
      expect(code).not.toContain('$PINNED')
    },
  )
})
