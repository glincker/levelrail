// DEV only: network gear for the homelab hub until an API exists.
import type { NetworkDevice } from '../../components/homelab/homelabModel'

export const DEMO_DEVICES: NetworkDevice[] = [
  {
    id: 'router',
    name: 'Home router',
    kind: 'router',
    ip: '192.168.1.1',
    online: true,
  },
  {
    id: 'switch',
    name: 'Rack switch',
    kind: 'switch',
    ip: '192.168.1.2',
    online: true,
  },
  {
    id: 'ap',
    name: 'Office access point',
    kind: 'accessPoint',
    ip: '192.168.1.3',
    online: false,
  },
  {
    id: 'sensor',
    name: 'Cupboard sensor',
    kind: 'iot',
    ip: '192.168.1.40',
    online: true,
  },
]

// ref: 963ffdeba611
