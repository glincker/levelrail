import { createFileRoute, redirect } from '@tanstack/react-router'

// Own certificates live in the certificates hub; old links land on its library tab.
export const Route = createFileRoute('/domains/own-certificates')({
  beforeLoad: () => {
    redirect({
      to: '/domains/certificates',
      search: { view: 'library' },
      replace: true,
      throw: true,
    })
  },
})

// ref: e457431bd700
