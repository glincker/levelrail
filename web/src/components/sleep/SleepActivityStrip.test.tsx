import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { SleepActivityStrip } from './SleepActivityStrip'

describe('SleepActivityStrip', () => {
  it('says what keeps the app awake', () => {
    render(
      <AllI18n>
        <SleepActivityStrip
          activity={{
            open_connections: 0,
            idle_for_seconds: 5,
            held_by: 'shop-api: real request',
          }}
        />
      </AllI18n>,
    )
    expect(
      screen.getByText('Kept awake by shop-api: real request'),
    ).toBeTruthy()
  })
})
