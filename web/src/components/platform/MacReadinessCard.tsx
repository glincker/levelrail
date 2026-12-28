import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  ServerGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { SettingsSection } from '@/components/settingsKit/SettingsSection'
import { useMacReadiness } from '../../queries/macReadiness'
import { CommandBlock } from '../ui/code-block'

/** Shown only when the control plane runs on macOS. */
export function MacReadinessCard() {
  const { t } = useTranslation('macReadiness')
  const data = useMacReadiness().data
  if (!data?.applies) return null
  const open = data.checks.filter((c) => c.status !== 'ok').length

  return (
    <SettingsSection
      id="mac-readiness"
      icon={<ServerGlassIcon className="size-5" />}
      title={t('title')}
      info={t('description')}
      summary={t('toCheck', { count: open })}
      status={
        <Badge variant={open === 0 ? 'success' : 'outline'}>
          {t('toCheck', { count: open })}
        </Badge>
      }
      keywords="mac filevault sleep restart login launchd"
    >
      <ul className="divide-y divide-border p-4">
        {data.checks.map((c) => (
          <li key={c.code} className="space-y-1 py-2 text-sm">
            <p className="flex items-center gap-2 font-medium">
              {c.status === 'ok' ? (
                <CircleCheckGlassIcon
                  className="size-4 text-tone-success"
                  aria-label={c.status}
                />
              ) : (
                <CircleAlertGlassIcon
                  className="size-4 text-tone-warning"
                  aria-label={c.status}
                />
              )}
              {c.name}
            </p>
            <p className="text-xs text-muted-foreground">{c.message}</p>
            {c.fix ? (
              <CommandBlock
                code={c.fix}
                prompt={false}
                wrap
                className="p-1.5 text-xs"
              />
            ) : null}
          </li>
        ))}
      </ul>
    </SettingsSection>
  )
}

// ref: df380c45aa36
