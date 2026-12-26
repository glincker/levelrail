import { fireEvent, render, screen } from '@testing-library/react'
import { beforeAll, describe, expect, it } from 'vitest'
import i18n from '../../i18n'
import { MoreSection } from './MoreSection'

describe('MoreSection', () => {
  beforeAll(async () => {
    await i18n.loadNamespaces('appOverview')
  })

  it('names what is inside and opens from a button', () => {
    render(<MoreSection>inside</MoreSection>)
    expect(screen.getByText('Resources, notes, links and labels')).toBeTruthy()
    expect(screen.queryByText('inside')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Show details' }))
    expect(screen.getByText('inside')).toBeTruthy()
  })
})
