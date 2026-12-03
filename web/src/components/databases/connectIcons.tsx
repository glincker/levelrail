import {
  FileTextGlassIcon,
  GlobeGlassIcon,
  LinkGlassIcon,
  MonitorGlassIcon,
  PackageGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon, type BrandIconName } from '@/components/BrandIcon'
import type { ConnectFramework, ConnectMode } from '@/lib/connectSnippets'

type Glyph = typeof LinkGlassIcon
type IconSpec = { brand: BrandIconName; mono?: boolean } | { glyph: Glyph }

const ICONS: Record<ConnectFramework, IconSpec> = {
  springYaml: { brand: 'spring' },
  springProperties: { brand: 'spring' },
  django: { brand: 'django', mono: true },
  rails: { brand: 'ruby' },
  prisma: { brand: 'prisma', mono: true },
  drizzle: { brand: 'drizzle', mono: true },
  sqlalchemy: { brand: 'sqlalchemy' },
  node: { brand: 'node' },
  python: { brand: 'python' },
  go: { brand: 'go', mono: true },
  dotnet: { brand: 'dotnet' },
  jdbc: { brand: 'java' },
  compose: { brand: 'docker' },
  url: { glyph: LinkGlassIcon },
  env: { glyph: FileTextGlassIcon },
  cli: { glyph: TerminalGlassIcon },
}

export const CONNECT_MODE_ICONS: Record<ConnectMode, Glyph> = {
  host: MonitorGlassIcon,
  internal: PackageGlassIcon,
  remote: GlobeGlassIcon,
}

/** Decorative mark for a snippet choice; the visible label names it. */
export function ConnectIcon({ id }: Readonly<{ id: ConnectFramework }>) {
  const spec = ICONS[id]
  if ('brand' in spec) {
    return (
      <BrandIcon
        name={spec.brand}
        mono={spec.mono}
        className="size-4 shrink-0"
      />
    )
  }
  const Mark = spec.glyph
  return <Mark className="size-4 shrink-0" aria-hidden="true" />
}

// ref: e778c2757b5c
