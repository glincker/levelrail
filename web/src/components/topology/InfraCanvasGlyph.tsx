import {
  CalendarClockGlassIcon,
  CertificateGlassIcon,
  CpuGlassIcon,
  DatabaseGlassIcon,
  GlobeGlassIcon,
  LayersGlassIcon,
  ServerGlassIcon,
  SplitGlassIcon,
  WorkflowGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon, type BrandIconName } from '@/components/BrandIcon'
import type { ProjectTopologyNodeKind } from '../../types/projectTopology'
import { brandSurfaceClass } from '../../lib/engineBrand'
import { cn } from '@/lib/utils'

const KIND_ICON = {
  app: LayersGlassIcon,
  database: DatabaseGlassIcon,
  volume: ServerGlassIcon,
  domain: GlobeGlassIcon,
  load_balancer: SplitGlassIcon,
  node: CpuGlassIcon,
  ingress: CertificateGlassIcon,
  cron: CalendarClockGlassIcon,
  pipeline: WorkflowGlassIcon,
} as const

export function NodeGlyph({
  kind,
  brand,
}: {
  kind: ProjectTopologyNodeKind
  brand?: BrandIconName | null
}) {
  if (brand) {
    return (
      <BrandIcon
        name={brand}
        className={cn('size-5 shrink-0', brandSurfaceClass(brand))}
      />
    )
  }
  const Icon = KIND_ICON[kind]
  return (
    <Icon
      className="size-5 shrink-0 text-muted-foreground"
      aria-hidden="true"
    />
  )
}

// ref: b0db2d1f56fe
