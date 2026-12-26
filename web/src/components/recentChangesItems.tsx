import type { ReactNode } from 'react'
import {
  GlobeGlassIcon,
  KeyGlassIcon,
  MaximizeGlassIcon,
  PowerGlassIcon,
  RocketGlassIcon,
  Share2GlassIcon,
  SlidersHorizontalGlassIcon,
  SnowflakeGlassIcon,
  UndoGlassIcon,
  WrenchGlassIcon,
} from '@thesvg/ui-react'
import type { TimelineItem, Tone } from '@/components/kit'
import type { AppChange } from '../queries/appChanges'
import { LikelyCause } from './LikelyCause'

const KIND_ICON: Record<AppChange['kind'], ReactNode> = {
  deploy: <RocketGlassIcon size="1.4em" />,
  rollback: <UndoGlassIcon size="1.4em" />,
  config: <SlidersHorizontalGlassIcon size="1.4em" />,
  env: <KeyGlassIcon size="1.4em" />,
  secret: <KeyGlassIcon size="1.4em" />,
  domain: <GlobeGlassIcon size="1.4em" />,
  scale: <MaximizeGlassIcon size="1.4em" />,
  loadbalancer: <Share2GlassIcon size="1.4em" />,
  freeze: <SnowflakeGlassIcon size="1.4em" />,
  maintenance: <WrenchGlassIcon size="1.4em" />,
  lifecycle: <PowerGlassIcon size="1.4em" />,
}

function kindTone(c: AppChange): Tone {
  if (c.likely_cause) return 'warning'
  if (c.title.endsWith('failed')) return 'danger'
  return 'neutral'
}

export function toTimelineItems(
  changes: AppChange[],
  likely: ReactNode = <LikelyCause />,
): TimelineItem[] {
  return changes.map((c, i) => ({
    id: `${c.ref ?? c.kind}-${c.at}-${i}`,
    at: c.at,
    icon: KIND_ICON[c.kind],
    tone: kindTone(c),
    title: c.title,
    detail:
      [c.keys?.length ? c.keys.join(', ') : '', c.detail ?? '']
        .filter(Boolean)
        .join(' - ') || undefined,
    actor: c.actor || undefined,
    badge: c.likely_cause ? likely : undefined,
  }))
}

// ref: 377ff3b97d88
