import { render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { SAVE_EFFECTS, resourceSetting } from '../lib/saveEffects'
import { SaveEffect } from './SaveEffect'

function show(node: ReactNode) {
  return render(<AllI18n>{node}</AllI18n>)
}

describe('SaveEffect', () => {
  it('says nothing while the form is clean or nothing running changes', () => {
    show(
      <>
        <SaveEffect setting="appPort" dirty={false} />
        <SaveEffect setting="appSleep" dirty />
      </>,
    )
    expect(screen.queryByRole('status')).toBeNull()
  })

  it.each([
    [1, /one copy there is a short gap/],
    [2, /replace the running containers/],
    [undefined, /replace the running containers/],
  ])('words the gap for %s copies', (copies, want) => {
    show(<SaveEffect setting="appPort" dirty copies={copies} />)
    expect(screen.getByRole('status').textContent).toMatch(want)
  })

  it('covers every wired setting', () => {
    for (const setting of [
      'appPort',
      'appResources',
      'appResourceRemoval',
      'appReadOnlyRoot',
      'appGpu',
      'appHealth',
      'appStrategy',
      'appReplicas',
      'appLabels',
      'appVolumes',
      'appHooks',
      'dbPublicAccess',
    ] as const) {
      expect(SAVE_EFFECTS[setting]).not.toBe('none')
    }
  })
})

describe('resourceSetting', () => {
  it.each([
    [false, false, false, 'appResources'],
    [false, false, true, 'appResourceRemoval'],
    [false, true, true, 'appGpu'],
    [true, true, true, 'appReadOnlyRoot'],
  ])('%s %s %s', (readOnlyRoot, gpu, limitRemoved, want) => {
    expect(resourceSetting({ readOnlyRoot, gpu, limitRemoved })).toBe(want)
  })
})
