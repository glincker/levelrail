// Lets the default mutation toast step aside when the caller shows its own error.
let unclaimed = false
const pending: ReturnType<typeof setTimeout>[] = []

export function noteErrorToast(): void {
  unclaimed = true
  // A toast nobody claimed in the same run came from a catch block, so it replaces a queued default.
  queueMicrotask(() => {
    if (claimErrorToast()) clearTimeout(pending.pop())
  })
}

export function claimErrorToast(): boolean {
  const claimed = unclaimed
  unclaimed = false
  return claimed
}

export function queueDefaultToast(show: () => void): void {
  const timer = setTimeout(() => {
    pending.splice(pending.indexOf(timer), 1)
    show()
    claimErrorToast()
  }, 0)
  pending.push(timer)
}

// ref: 04f7d7b24292
