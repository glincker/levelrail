import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { NewerMajorHint } from './NewerMajorHint'

describe('NewerMajorHint', () => {
  it('hands the newer major back when used', async () => {
    const onUse = vi.fn()
    render(<NewerMajorHint version="18" onUse={onUse} />)
    await userEvent.click(await screen.findByRole('button'))
    expect(onUse).toHaveBeenCalledWith('18')
  })
})
