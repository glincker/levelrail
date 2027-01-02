import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import {
  Link,
  RouterProvider,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
} from '@tanstack/react-router'
import { CommonI18n } from '@/test/commonI18n'
import { useNewAppGuard } from './useNewAppGuard'

function Page() {
  const guard = useNewAppGuard()
  return (
    <div>
      {guard.node}
      <input aria-label="name" onChange={guard.markDirty} />
      <button type="button" onClick={guard.release}>
        created
      </button>
      <Link to="/login">leave</Link>
    </div>
  )
}

async function mount() {
  const root = createRootRoute()
  const router = createRouter({
    routeTree: root.addChildren([
      createRoute({
        getParentRoute: () => root,
        path: '/',
        component: Page,
      }),
      createRoute({
        getParentRoute: () => root,
        path: '/login',
        component: () => <p>other page</p>,
      }),
    ]),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  await router.load()
  render(
    <CommonI18n>
      <RouterProvider router={router} />
    </CommonI18n>,
  )
  fireEvent.change(await screen.findByLabelText('name'), {
    target: { value: 'web' },
  })
}

describe('useNewAppGuard', () => {
  it('blocks leaving a filled form', async () => {
    await mount()
    fireEvent.click(screen.getByText('leave'))
    expect(
      await screen.findByText('Discard unsaved changes?'),
    ).toBeInTheDocument()
  })

  it('lets a created app navigate', async () => {
    await mount()
    fireEvent.click(screen.getByText('created'))
    fireEvent.click(screen.getByText('leave'))
    expect(await screen.findByText('other page')).toBeInTheDocument()
  })
})
