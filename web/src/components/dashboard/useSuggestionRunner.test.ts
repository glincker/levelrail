import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { useSuggestionRunner } from './useSuggestionRunner'

const { navigate, setAiChatSeed, runRowAction } = vi.hoisted(() => ({
  runRowAction: vi.fn(),
  navigate: vi.fn(),
  setAiChatSeed: vi.fn(),
}))
vi.mock('@tanstack/react-router', () => ({ useNavigate: () => navigate }))
vi.mock('../../hooks/usePaletteAppActions', () => ({
  usePaletteAppActions: () => ({ restartApp: vi.fn(), redeployApp: vi.fn() }),
}))
vi.mock('../../lib/aiChatSeed', () => ({ setAiChatSeed }))
vi.mock('@tanstack/react-query', () => ({ useQueryClient: () => ({}) }))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('../../lib/rowRuns', () => ({ runRowAction }))

describe('useSuggestionRunner: ask-ai', () => {
  it('seeds the chat and navigates to the AI assistant', () => {
    const { result } = renderHook(() => useSuggestionRunner())
    act(() => {
      result.current({ kind: 'ask-ai', message: 'Help me fix this: web.' })
    })
    expect(setAiChatSeed).toHaveBeenCalledWith('Help me fix this: web.')
    expect(navigate).toHaveBeenCalledWith({ to: '/ai-assistant' })
  })
})

describe('useSuggestionRunner: row runs', () => {
  it('runs a backup from the row instead of navigating away', async () => {
    navigate.mockClear()
    const { result } = renderHook(() => useSuggestionRunner())
    act(() => {
      result.current({ kind: 'backup-now', database: 'db1' })
    })
    await waitFor(() => {
      expect(runRowAction).toHaveBeenCalledWith(
        'backup-now',
        'db1',
        expect.anything(),
        expect.anything(),
      )
    })
    expect(navigate).not.toHaveBeenCalled()
  })

  it('opens the cleanup page for the cleanup action', () => {
    const { result } = renderHook(() => useSuggestionRunner())
    act(() => {
      result.current({ kind: 'cleanup' })
    })
    expect(navigate).toHaveBeenCalledWith({
      to: '/settings/cleanup',
      search: { tab: 'disk' },
    })
  })
})
