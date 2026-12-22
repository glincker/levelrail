import { nodeProviderEntry } from '@/lib/nodeProviders/registry'

export function providerNameKey(name: string) {
  return nodeProviderEntry(name)?.nameKey ?? null
}

export function providerHintKey(name: string) {
  return nodeProviderEntry(name)?.hintKey ?? null
}

// ref: 2173ebbf75c6
