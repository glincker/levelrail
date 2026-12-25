import { act, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AiChatComposer } from './AiChatComposer'
import { resetAiChatSeedForTests, setAiChatDraft } from '../lib/aiChatSeed'

describe('AiChatComposer draft', () => {
  afterEach(() => {
    resetAiChatSeedForTests()
  })

  it('fills the composer from a palette draft without sending', () => {
    const onSend = vi.fn()
    setAiChatDraft('why is my site down')
    render(<AiChatComposer onSend={onSend} disabled={false} />)
    const box = screen.getByRole('textbox')
    expect(box).toHaveProperty('value', 'why is my site down')
    act(() => {
      setAiChatDraft('and now')
    })
    expect(box).toHaveProperty('value', 'and now')
    expect(onSend).not.toHaveBeenCalled()
  })
})
