import { renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { readLinkToken, useLinkToken } from './linkToken'

afterEach(() => {
  window.history.replaceState(null, '', '/')
})

describe('link tokens', () => {
  it('prefers the fragment and falls back to a legacy query token', () => {
    expect(readLinkToken('#token=new', 'old')).toBe('new')
    expect(readLinkToken('', 'old')).toBe('old')
    expect(readLinkToken('')).toBe('')
  })

  it.each(['/reset-password#token=abc', '/accept-invite?token=abc'])(
    'leaves no token in the URL after mount: %s',
    (path) => {
      window.history.replaceState(null, '', path)
      const query = new URLSearchParams(window.location.search).get('token')
      const { result } = renderHook(() => useLinkToken(query ?? undefined))
      expect(result.current).toBe('abc')
      expect(window.location.href).not.toContain('abc')
    },
  )
})
