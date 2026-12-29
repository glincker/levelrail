import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { StorageVerdict } from './StorageVerdict'

const base = {
  freeBytes: 4,
  totalBytes: 10,
  health: 'healthy' as const,
  safeReclaimableBytes: 0,
  forecastDays: 20,
}

describe('StorageVerdict forecast', () => {
  it.each([
    [45, /Full in 20 to 45 days/],
    [null, /Full in 20 days or later/],
    [20.2, /Full in about 20 days/],
    [undefined, /Full in about 20 days/],
  ])('words a latest date of %s', async (latest, text) => {
    renderWithQueryI18n(
      <StorageVerdict {...base} forecastLatestDays={latest} />,
    )
    expect(await screen.findByText(text)).toBeInTheDocument()
  })
})
