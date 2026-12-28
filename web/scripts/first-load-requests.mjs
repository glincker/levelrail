// Same-origin files index.html fetches before first paint: scripts,
// stylesheets and preloads. Icons and the web manifest do not block paint.
const BLOCKING_RELS = new Set(['stylesheet', 'preload', 'modulepreload'])

function attr(tag, name) {
  return tag.match(new RegExp(`\\s${name}="([^"]*)"`))?.[1]
}

export function firstLoadRequests(html) {
  const urls = new Set()
  const markup = html.replace(/<!--[\s\S]*?-->/g, '')
  for (const [tag, name] of markup.matchAll(/<(script|link)\b[^>]*>/g)) {
    if (name === 'link' && !BLOCKING_RELS.has(attr(tag, 'rel'))) continue
    const url = attr(tag, name === 'script' ? 'src' : 'href')
    if (url?.startsWith('/') && !url.startsWith('//')) urls.add(url)
  }
  return [...urls]
}
