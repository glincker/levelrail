import { fireEvent, screen } from '@testing-library/react'

/** Pastes text into the control with this label, as the clipboard would. */
export function pasteInto(label: string | RegExp, text: string) {
  fireEvent.paste(screen.getByLabelText(label), {
    clipboardData: { getData: () => text },
  })
}
