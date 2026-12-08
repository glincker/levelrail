import { useEffect, useState } from 'react'

// Emailed links carry the token in the fragment; links sent earlier used the query.
export function readLinkToken(hash: string, queryToken = ''): string {
  return new URLSearchParams(hash.replace(/^#/, '')).get('token') || queryToken
}

// Keeps the token in memory only and drops it from the address bar and history.
export function useLinkToken(queryToken?: string): string {
  const [token] = useState(() =>
    readLinkToken(window.location.hash, queryToken),
  )
  useEffect(() => {
    const url = new URL(window.location.href)
    if (!url.hash.includes('token=') && !url.searchParams.has('token')) {
      return
    }
    url.hash = ''
    url.searchParams.delete('token')
    window.history.replaceState(
      window.history.state,
      '',
      url.pathname + url.search,
    )
  }, [])
  return token
}

// ref: c5af4dccf56f
