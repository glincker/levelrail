export interface RegistryLogin {
  name: string
  host: string
}

// The registry a reference pulls from, named as stored logins name it.
export function imageRegistryHost(ref: string): string {
  const slash = ref.indexOf('/')
  const first = slash < 0 ? '' : ref.slice(0, slash).toLowerCase()
  const isHost = /[.:]/.test(first) || first === 'localhost'
  if (!isHost || first === 'index.docker.io') return 'docker.io'
  return first === 'registry-1.docker.io' ? 'docker.io' : first
}

// ref: e17155c184e8
