// Where a sign-in with a temporary password stands on this page load. The server
// enforces the change itself, this only decides which screen is shown.
type Stage = 'off' | 'due' | 'optional'

let stage: Stage = 'off'

/** Records what the server said about the session that just started or was found at boot. */
export function settlePasswordDue(required: boolean): void {
  stage = required ? 'due' : 'off'
}

/** True while the session can do nothing but set a new password. */
export function isPasswordDue(): boolean {
  return stage === 'due'
}

/** The password is set: the wizard stays open for its optional steps. */
export function passwordSet(): void {
  stage = 'optional'
}

/** False on a reload during the optional steps, which counts as skipping them. */
export function isPasswordWizardOpen(): boolean {
  return stage !== 'off'
}

export const SET_PASSWORD_PATH = '/set-password'

// ref: 179026020b9e
