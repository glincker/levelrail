import { describe, expect, it } from 'vitest'
import { dirError, hostError, parseChange, withUpstream } from './flowModel'

describe('hostError', () => {
  it.each(['10.0.0.5', 'edge.example.com', 'host.docker.internal', 'fd00::1'])(
    'accepts %s',
    (value) => expect(hostError(value)).toBeNull(),
  )
  it.each([
    ['', 'required'],
    ['http://edge.example.com', 'host'],
    ['10.0.0.300', 'host'],
    ['10.0.0', 'host'],
    ['two words', 'host'],
  ])('refuses %j', (value, error) => expect(hostError(value)).toBe(error))
})

describe('dirError', () => {
  it('refuses relative, climbing and spaced paths', () => {
    expect(dirError('/etc/nginx/conf.d')).toBeNull()
    expect(dirError('etc/nginx')).toBe('absolute')
    expect(dirError('/etc/../root')).toBe('dir')
    expect(dirError('/etc/my dir')).toBe('dir')
  })
})

describe('withUpstream', () => {
  it('replaces only the upstream address and brackets IPv6', () => {
    const snippet = 'reverse_proxy host.docker.internal:8088'
    expect(withUpstream(snippet, 'host.docker.internal', 'fd00::1')).toBe(
      'reverse_proxy [fd00::1]:8088',
    )
    expect(withUpstream(snippet, 'host.docker.internal', ' ')).toBe(snippet)
  })
})

describe('parseChange', () => {
  it('keeps the old value beside the new one', () => {
    expect(parseChange('dynamic_dir: /old -> /new')).toEqual({
      type: 'value',
      field: 'dynamic_dir',
      from: '/old',
      to: '/new',
    })
    expect(parseChange('write a.yml')).toMatchObject({ type: 'file' })
  })
})
