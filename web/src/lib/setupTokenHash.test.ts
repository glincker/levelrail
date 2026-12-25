import { describe, expect, it } from 'vitest'
import { setupTokenFromHash, setupTokenFromLink } from './setupTokenHash'

describe('setupTokenFromHash', () => {
  it.each([
    ['#setup=abc123', 'abc123'],
    ['setup=abc123', 'abc123'],
    ['#setup=', undefined],
    ['#other=1', undefined],
    ['', undefined],
  ])('%j -> %j', (hash, want) => {
    expect(setupTokenFromHash(hash)).toBe(want)
  })
})

describe('setupTokenFromLink', () => {
  it.each([
    ['http://192.0.2.1:8080/login#setup=abc123', 'abc123'],
    ['open: https://a.example/login#setup=abc123 \n', 'abc123'],
    ['abc123', undefined],
    ['https://a.example/login', undefined],
  ])('%j -> %j', (text, want) => {
    expect(setupTokenFromLink(text)).toBe(want)
  })
})
