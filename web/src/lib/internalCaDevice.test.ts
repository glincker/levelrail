import { describe, expect, it } from 'vitest'
import { phoneBaseUrl } from './internalCaDevice'

describe('phoneBaseUrl', () => {
  it.each([
    ['https://dash.example.com', undefined, 'https://dash.example.com'],
    ['http://192.168.1.5:8080', undefined, 'http://192.168.1.5:8080'],
    ['http://localhost:8080', 'https://dash.lan/', 'https://dash.lan'],
    ['http://192.168.1.5:8080', 'https://dash.lan', 'https://dash.lan'],
    ['http://192.168.1.5', 'https://localhost', 'http://192.168.1.5'],
    ['https://a.lan', 'http://b.lan', 'https://a.lan'],
    ['http://127.0.0.1:8080', undefined, null],
    ['http://localhost:8080', 'http://localhost:8080', null],
  ])('%s with %s gives %s', (origin, saved, want) => {
    expect(phoneBaseUrl(origin, saved)).toBe(want)
  })
})
