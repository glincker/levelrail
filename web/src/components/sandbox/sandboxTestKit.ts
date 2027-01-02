import { vi } from 'vitest'

/** jsdom lacks two browser APIs the terminal needs to open. */
export const stubTerminalWindow = () => {
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: false,
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    addListener: () => undefined,
    removeListener: () => undefined,
  }))
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe = () => undefined
      unobserve = () => undefined
      disconnect = () => undefined
    },
  )
}

/** A plan reply with every field the server sends. */
export const planReply = {
  tier: 'free',
  card_required: false,
  billing_url: 'https://dashboard.instabox.sh/billing',
  max_boxes: 0,
  max_box_vcpus: 2,
  max_box_mem_mib: 4096,
  max_box_disk_gib: 20,
  boxes_in_use: 0,
  cost_usd: 1.5,
  credits_usd: 0,
  remaining_usd: 0,
  period_end: '2027-01-31T00:00:00Z',
  starts_included: 0,
  starts_used: 0,
}

// ref: 54b1e9663851
