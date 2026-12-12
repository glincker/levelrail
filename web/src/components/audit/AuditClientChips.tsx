import { useTranslation } from 'react-i18next'
import {
  GlobeGlassIcon,
  LayoutDashboardGlassIcon,
  PlugGlassIcon,
  TerminalGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { CLIENT_KIND_LABELS, CLIENT_KIND_OPTIONS } from '@/queries/auditLog'

const ICONS: Record<(typeof CLIENT_KIND_OPTIONS)[number], UiIcon> = {
  cli: TerminalGlassIcon,
  dashboard: LayoutDashboardGlassIcon,
  mcp: PlugGlassIcon,
  api: GlobeGlassIcon,
}

export function AuditClientChips({
  value,
  onChange,
}: {
  value: string | undefined
  onChange: (next: string | undefined) => void
}) {
  const { t } = useTranslation('auditLog')
  return (
    <div
      role="group"
      aria-label={t('filters.clientLabel')}
      className="flex flex-wrap gap-2"
    >
      {CLIENT_KIND_OPTIONS.map((kind) => {
        const Icon = ICONS[kind]
        return (
          <Button
            key={kind}
            type="button"
            size="sm"
            variant={value === kind ? 'default' : 'outline'}
            aria-pressed={value === kind}
            onClick={() => {
              onChange(value === kind ? undefined : kind)
            }}
          >
            <Icon className="size-4" aria-hidden="true" />
            {CLIENT_KIND_LABELS[kind] ?? kind}
          </Button>
        )
      })}
    </div>
  )
}

// ref: 85f97b5b98f0
