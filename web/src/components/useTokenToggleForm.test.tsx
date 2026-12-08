import { act, renderHook } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { useTokenToggleForm } from './SettingsCard'

function setup(enableOnFirstToken?: boolean) {
  const mutation = {} as Parameters<
    typeof useTokenToggleForm
  >[0]['updateMutation']
  return renderHook(() =>
    useTokenToggleForm({
      settings: { enabled: false, has_token: false },
      updateMutation: mutation,
      disconnectMutation: {} as Parameters<
        typeof useTokenToggleForm
      >[0]['disconnectMutation'],
      requiredTokenMessage: '',
      saveSuccessTitle: '',
      disconnectSuccessTitle: '',
      enableOnFirstToken,
    }),
  )
}

describe('useTokenToggleForm', () => {
  it('leaves the switch alone when a first token is pasted', () => {
    const { result } = setup()
    act(() => result.current.setToken('tok'))
    expect(result.current.enabled).toBe(false)
  })

  it('turns the switch on only where asked to', () => {
    const { result } = setup(true)
    act(() => result.current.setToken('tok'))
    expect(result.current.enabled).toBe(true)
  })
})
