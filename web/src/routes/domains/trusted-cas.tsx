import { createFileRoute, redirect } from '@tanstack/react-router'

// Trusted CAs live in the certificates hub; old links land on its trust tab.
export const Route = createFileRoute('/domains/trusted-cas')({
  beforeLoad: () => {
    redirect({
      to: '/domains/certificates',
      search: { view: 'trust' },
      replace: true,
      throw: true,
    })
  },
})

// ref: 5e12f8e9e59a
