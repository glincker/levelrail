import { describe, expect, it } from 'vitest'
import { render } from '@testing-library/react'
import { DurationBar } from './DurationBar'

const fill = (value: number, max: number) =>
  render(<DurationBar value={value} max={max} />)
    .container.querySelectorAll('rect')[1]
    ?.getAttribute('width')

describe('DurationBar', () => {
  it('scales to the longest row and keeps a visible minimum', () => {
    expect(fill(60, 120)).toBe('50%')
    expect(fill(120, 120)).toBe('100%')
    expect(fill(1, 1000)).toBe('4%')
    expect(fill(5, 0)).toBeUndefined()
  })
})
