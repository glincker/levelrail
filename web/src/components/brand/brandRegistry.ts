import type { BrandIconName } from '../BrandIcon'

export type BrandKind = 'ca' | 'dns' | 'host'

export interface BrandEntry {
  name: string
  kind: BrandKind
  // No icon means the thesvg mapping has no mark: a monogram chip shows.
  icon?: BrandIconName
  // Self-signed and internal CAs have no brand, so they get a shield glyph.
  shield?: boolean
}

// Slugs differ by case and separators across API fields; compare letters and digits only.
export function normalizeBrandSlug(raw: string): string {
  return raw.toLowerCase().replace(/[^a-z0-9]/g, '')
}

const E = (
  kind: BrandKind,
  name: string,
  icon?: BrandIconName,
  shield?: boolean,
): BrandEntry => ({ name, kind, icon, shield })

const REGISTRY: Record<string, BrandEntry> = {
  google: E('ca', 'Google Trust Services', 'google'),
  googletrustservices: E('ca', 'Google Trust Services', 'google'),
  gts: E('ca', 'Google Trust Services', 'google'),
  letsencrypt: E('ca', "Let's Encrypt", 'letsencrypt'),
  digicert: E('ca', 'DigiCert'),
  sectigo: E('ca', 'Sectigo'),
  comodo: E('ca', 'Comodo'),
  zerossl: E('ca', 'ZeroSSL'),
  sslcom: E('ca', 'SSL.com'),
  buypass: E('ca', 'Buypass'),
  globalsign: E('ca', 'GlobalSign'),
  godaddy: E('dns', 'GoDaddy', 'godaddy'),
  amazon: E('ca', 'Amazon', 'aws'),
  cloudflareoriginca: E('ca', 'Cloudflare Origin CA', 'cloudflare'),
  cloudflareorigin: E('ca', 'Cloudflare Origin CA', 'cloudflare'),
  selfsigned: E('ca', 'Self-signed', undefined, true),
  internal: E('ca', 'Internal CA', undefined, true),
  internalca: E('ca', 'Internal CA', undefined, true),
  cloudflare: E('dns', 'Cloudflare', 'cloudflare'),
  route53: E('dns', 'Route 53', 'route53'),
  awsroute53: E('dns', 'Route 53', 'route53'),
  namecheap: E('dns', 'Namecheap', 'namecheap'),
  porkbun: E('dns', 'Porkbun', 'porkbun'),
  hetzner: E('dns', 'Hetzner', 'hetzner'),
  digitalocean: E('dns', 'DigitalOcean', 'digitalocean'),
  vercel: E('dns', 'Vercel', 'vercel'),
  netlify: E('dns', 'Netlify', 'netlify'),
  gandi: E('dns', 'Gandi', 'gandi'),
  googledomains: E('dns', 'Google Domains', 'google'),
  spaceship: E('dns', 'Spaceship', 'spaceship'),
  hostinger: E('dns', 'Hostinger', 'hostinger'),
  namecom: E('dns', 'Name.com'),
  ngrok: E('host', 'ngrok', 'ngrok'),
  tailscale: E('host', 'Tailscale', 'tailscale'),
  caddy: E('host', 'Caddy', 'caddy'),
  traefik: E('host', 'Traefik', 'traefik'),
}

// "lets_encrypt" -> "Lets Encrypt": readable, never throws on an unknown slug.
export function humanizeSlug(raw: string): string {
  const words = raw
    .trim()
    .split(/[\s_-]+/)
    .filter(Boolean)
  if (words.length === 0) return '-'
  return words.map((w) => w.charAt(0).toUpperCase() + w.slice(1)).join(' ')
}

export interface ResolvedBrand {
  name: string
  entry: BrandEntry | undefined
}

export function resolveBrand(raw: string | undefined | null): ResolvedBrand {
  const slug = raw ?? ''
  const entry = REGISTRY[normalizeBrandSlug(slug)]
  return { name: entry?.name ?? humanizeSlug(slug), entry }
}

// Registered brands that have no mark in the thesvg mapping (monogram chip).
export function brandsWithoutLogo(): string[] {
  return Object.entries(REGISTRY)
    .filter(([, e]) => !e.icon && !e.shield)
    .map(([slug]) => slug)
}

// ref: 8a385b9fdb83
