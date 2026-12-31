import { describe, expect, it } from 'vitest'
import type { AppContainer } from '../types/appContainers'
import { currentRunning } from './currentReplicas'

const replica = (name: string, previous?: boolean) =>
  ({ name, state: 'running', previous }) as AppContainer

describe('currentRunning', () => {
  it('leaves a held previous release out of the count', () => {
    const got = currentRunning([replica('old', true), replica('new')])
    expect(got.map((c) => c.name)).toEqual(['new'])
  })

  it('keeps the previous release while it is all that serves', () => {
    expect(currentRunning([replica('old', true)])).toHaveLength(1)
  })
})
