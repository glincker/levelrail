import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NameChips } from './certificates/CertRowParts'

afterEach(() => {
  vi.restoreAllMocks()
})

describe('certificate name chips', () => {
  it('reveals a clipped domain name on hover', async () => {
    vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockReturnValue(200)
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(100)
    const name = 'a-very-long-subdomain.example.com'
    render(<NameChips names={[name]} />)
    fireEvent.mouseEnter(screen.getByText(name))
    expect(await screen.findByRole('tooltip')).toHaveTextContent(name)
  })
})
