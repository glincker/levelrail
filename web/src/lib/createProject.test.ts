import { beforeEach, describe, expect, it } from 'vitest'
import {
  defaultCreateProject,
  forgetViewedProject,
  rememberViewedProject,
  startCreateInProject,
} from './createProject'
import { getProjectScope, setProjectScope } from './projectScope'

beforeEach(() => {
  setProjectScope('')
  forgetViewedProject('p1')
})

describe('createProject', () => {
  it('prefills the last viewed project until it is forgotten', () => {
    startCreateInProject('p1')
    expect(defaultCreateProject()).toBe('p1')
    expect(getProjectScope()).toBe('')
    forgetViewedProject('p1')
    expect(defaultCreateProject()).toBe('')
  })

  it('moves an active scope to the project being created in', () => {
    rememberViewedProject('old')
    setProjectScope('other')
    expect(defaultCreateProject()).toBe('other')
    startCreateInProject('p1')
    expect(defaultCreateProject()).toBe('p1')
  })
})
