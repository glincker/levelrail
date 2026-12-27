import { expect, it } from 'vitest'
import { sceneState } from './sceneState'

it('only settles the sign-in artwork after the final challenge', () => {
  const idle = { isPending: false, isError: false }
  expect(sceneState({ ...idle, isPending: true })).toBe('verifying')
  expect(sceneState({ ...idle, isError: true })).toBe('error')
  for (const data of [
    undefined,
    { mfa_required: true },
    { approval_required: true },
    { message: 'sent' },
  ]) {
    expect(sceneState({ ...idle, data })).toBeUndefined()
  }
  expect(sceneState({ ...idle, data: { username: 'sample' } })).toBe('success')
})
