// DEV only: one working link, one waiting for its phrase and one suspended.
import type { ServerLink, ServerLinkPairing } from '../../queries/serverLinks'
import { NO_FIXTURE, type AreaRead } from './noFixture'

const base = {
  grants: [],
  created_by: 'dana',
  created_at: '2026-01-10T09:00:00Z',
}

const links = (projects: string[]): ServerLink[] => [
  {
    ...base,
    id: 'lnk_office',
    name: 'Office server',
    role: 'dial',
    state: 'active',
    peer_name: 'office-box',
    grants: projects.slice(0, 2).map((target) => ({ kind: 'status', target })),
    last_seen_at: '2026-01-12T08:30:00Z',
  },
  {
    ...base,
    id: 'lnk_cabin',
    name: 'Cabin server',
    role: 'listen',
    address: 'home.example.net:7443',
    state: 'pending',
    peer_name: 'cabin-mini',
    created_at: '2026-01-11T09:00:00Z',
  },
  {
    ...base,
    id: 'lnk_lab',
    name: 'Lab server',
    role: 'listen',
    address: 'home.example.net:7443',
    state: 'suspended',
    state_reason: 'suspended here',
    peer_name: 'lab-node',
    created_at: '2026-01-09T09:00:00Z',
  },
]

const PAIRING: ServerLinkPairing = {
  phrase: 'amber harbor seven violin meadow',
  peer_name: 'cabin-mini',
  peer_fingerprint: 'demo0fingerprint',
}

export const serverLinksRead: AreaRead = (data, url) => {
  if (url.pathname === '/api/v1/server-links')
    return {
      available: true,
      emergency_locked: false,
      links: data.apps.length > 0 ? links(data.projects.map((p) => p.id)) : [],
    }
  if (url.pathname === '/api/v1/server-links/lnk_cabin/pairing') return PAIRING
  return NO_FIXTURE
}

// ref: 458ecbc5a13d
