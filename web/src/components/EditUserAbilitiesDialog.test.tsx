import { Suspense, useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import type { UserResource } from '../queries/users'
import { EditUserAbilitiesDialog } from './EditUserAbilitiesDialog'

const user = {
  id: 'user_1',
  email: 'g@example.com',
  abilities: ['read'],
} as UserResource

function Harness() {
  const [open, setOpen] = useState(false)
  return (
    <>
      <button type="button" onClick={() => setOpen(true)}>
        row menu
      </button>
      <EditUserAbilitiesDialog
        user={user}
        controlled={{ open, onOpenChange: setOpen }}
      />
    </>
  )
}

describe('EditUserAbilitiesDialog', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('drops unsaved picks when reopened from the row menu', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('[]'))),
    )
    renderWithQueryI18n(
      <Suspense fallback={null}>
        <Harness />
      </Suspense>,
    )

    fireEvent.click(await screen.findByText('row menu'))
    const before = (await screen.findAllByRole('checkbox')).map((c) =>
      c.getAttribute('aria-checked'),
    )
    fireEvent.click(screen.getAllByRole('checkbox')[1]!)
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    fireEvent.click(screen.getByText('row menu'))

    const after = (await screen.findAllByRole('checkbox')).map((c) =>
      c.getAttribute('aria-checked'),
    )
    expect(after).toEqual(before)
  })

  it('says why Save is disabled with nothing picked', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('[]'))),
    )
    renderWithQueryI18n(
      <Suspense fallback={null}>
        <Harness />
      </Suspense>,
    )

    fireEvent.click(await screen.findByText('row menu'))
    const boxes = await screen.findAllByRole('checkbox')
    for (const box of boxes) {
      if (box.getAttribute('aria-checked') === 'true') fireEvent.click(box)
    }

    expect(screen.getByText(/Pick at least one ability/)).toBeTruthy()
  })
})
