import { lazy, Suspense, type ComponentProps } from 'react'

// Secondary sign-in views load on demand to keep the login chunk in budget.
const Terminal = lazy(() =>
  import('../TerminalSignIn').then((m) => ({ default: m.TerminalSignIn })),
)
const Code = lazy(() =>
  import('../CodeLoginForm').then((m) => ({ default: m.CodeLoginForm })),
)
const DeviceWait = lazy(() =>
  import('../NewDeviceApprovalWait').then((m) => ({
    default: m.NewDeviceApprovalWait,
  })),
)

export function TerminalSignIn(props: ComponentProps<typeof Terminal>) {
  return (
    <Suspense fallback={null}>
      <Terminal {...props} />
    </Suspense>
  )
}

export function CodeLoginForm(props: ComponentProps<typeof Code>) {
  return (
    <Suspense fallback={null}>
      <Code {...props} />
    </Suspense>
  )
}

export function NewDeviceApprovalWait(
  props: ComponentProps<typeof DeviceWait>,
) {
  return (
    <Suspense fallback={null}>
      <DeviceWait {...props} />
    </Suspense>
  )
}

// ref: e391ca3ad166
