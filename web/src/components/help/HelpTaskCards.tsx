import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ActivityGlassIcon,
  BookOpenGlassIcon,
  DatabaseGlassIcon,
  DeployGlassIcon,
  DownloadGlassIcon,
  GlobeGlassIcon,
  GraduationCapGlassIcon,
  LightbulbGlassIcon,
  ListGlassIcon,
  MaintenanceGlassIcon,
  PencilRulerGlassIcon,
  ServerGlassIcon,
  ShieldGlassIcon,
  UsersGlassIcon,
  WrenchGlassIcon,
} from '@thesvg/ui-react'
import { InlineDisclosure } from '@/components/ui/inline-disclosure'
import { groupByTask, type HelpTaskGroup } from '@/lib/helpTasks'
import type { DocCategory } from '@/types/docs'

const VISIBLE = 4

// Keyed on words in the docs index headings; first match wins.
const ICONS: [RegExp, typeof BookOpenGlassIcon][] = [
  [/tutorial/i, GraduationCapGlassIcon],
  [/install|getting started/i, DownloadGlassIcon],
  [/build|deployment options/i, WrenchGlassIcon],
  [/deploy/i, DeployGlassIcon],
  [/domain|ingress|tls/i, GlobeGlassIcon],
  [/database|backup/i, DatabaseGlassIcon],
  [/observab|monitor/i, ActivityGlassIcon],
  [/node/i, ServerGlassIcon],
  [/organization|access/i, UsersGlassIcon],
  [/security/i, ShieldGlassIcon],
  [/maintenance/i, MaintenanceGlassIcon],
  [/reference/i, ListGlassIcon],
  [/explanation/i, LightbulbGlassIcon],
  [/design/i, PencilRulerGlassIcon],
]

function DocLinks({ docs }: { docs: HelpTaskGroup['docs'] }) {
  return (
    <ul className="space-y-1">
      {docs.map((doc) => (
        <li key={doc.path}>
          <Link
            to="/help/$"
            params={{ _splat: doc.path.slice(1) }}
            className="inline-flex items-center text-sm text-primary underline-offset-2 hover:underline pointer-coarse:min-h-10"
          >
            {doc.title}
          </Link>
        </li>
      ))}
    </ul>
  )
}

export function HelpTaskCards({ categories }: { categories: DocCategory[] }) {
  const { t } = useTranslation('help')
  return (
    <div className="grid grid-cols-1 items-start gap-4 sm:grid-cols-2 xl:grid-cols-3">
      {groupByTask(categories).map((group) => {
        const Icon =
          ICONS.find(([re]) => re.test(group.name))?.[1] ?? BookOpenGlassIcon
        const rest = group.docs.slice(VISIBLE)
        return (
          <section
            key={group.name}
            aria-label={group.name}
            className="space-y-2 rounded-lg border border-border bg-card p-4"
          >
            <h3 className="flex items-center gap-2 text-sm font-semibold text-foreground">
              <Icon
                className="size-6 shrink-0 text-muted-foreground"
                aria-hidden="true"
              />
              {group.name}
            </h3>
            <DocLinks docs={group.docs.slice(0, VISIBLE)} />
            {rest.length > 0 ? (
              <InlineDisclosure
                summary={t('index.more', { count: rest.length })}
              >
                <DocLinks docs={rest} />
              </InlineDisclosure>
            ) : null}
          </section>
        )
      })}
    </div>
  )
}

// ref: 19ea138e1311
