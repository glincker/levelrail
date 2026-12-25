import { Suspense, lazy, type ComponentProps } from 'react'
import type { RootDirectoryPicker } from './RootDirectoryPicker'

// Lazy so the folder browser stays out of the wizard and source route chunks.
const Picker = lazy(() =>
  import('./RootDirectoryPicker').then((m) => ({
    default: m.RootDirectoryPicker,
  })),
)

export function RootDirectoryPickerSlot(
  props: ComponentProps<typeof RootDirectoryPicker>,
) {
  return (
    <Suspense fallback={null}>
      <Picker {...props} />
    </Suspense>
  )
}

// ref: f832fe90710c
