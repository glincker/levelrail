import { describe, expect, it } from 'vitest'
import { ApiError } from './apiError'
import { IDEMPOTENCY_HEADER, withKeyedInit } from './idempotencyKey'

function recorder(outcomes: (Error | null)[]) {
  const keys: string[] = []
  const send = (init: RequestInit) => {
    keys.push(
      (init.headers as Record<string, string>)[IDEMPOTENCY_HEADER] ?? '',
    )
    const err = outcomes.shift()
    return err ? Promise.reject(err) : Promise.resolve()
  }
  return { keys, send }
}

const init = { method: 'POST', body: '{"a":1}' }

describe('withKeyedInit', () => {
  it('reuses the key when no answer arrived, then makes a new one', async () => {
    const { keys, send } = recorder([new TypeError('offline')])
    await expect(withKeyedInit('/a', init, send)).rejects.toThrow('offline')
    await withKeyedInit('/a', init, send)
    await withKeyedInit('/a', init, send)
    expect(keys[0]).toBeTruthy()
    expect(keys[1]).toBe(keys[0])
    expect(keys[2]).not.toBe(keys[1])
  })

  it('takes a new key after the server answered or the body changed', async () => {
    const { keys, send } = recorder([
      new ApiError(500, 'boom'),
      new TypeError('offline'),
    ])
    await expect(withKeyedInit('/b', init, send)).rejects.toThrow('boom')
    await expect(withKeyedInit('/b', init, send)).rejects.toThrow('offline')
    await withKeyedInit('/b', { ...init, body: '{"a":2}' }, send)
    expect(new Set(keys).size).toBe(3)
  })
})
