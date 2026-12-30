import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ServerGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useAbilities } from '../../hooks/useAbilities'
import { isMountPath } from '../../lib/volumeSuggestion'
import type { DiagnosisFix } from '../../types/diagnosis'

export function VolumeMountFix({
  appName,
  fixes,
}: {
  appName: string
  fixes: DiagnosisFix[]
}) {
  const { t } = useTranslation('fixit')
  const { can } = useAbilities()
  const path = fixes
    .flatMap((f) => f.changes)
    .find((c) => c.field === 'volume.mount')?.to
  if (!path || !isMountPath(path) || !can('write')) return null
  return (
    <Button
      variant="outline"
      size="sm"
      nativeButton={false}
      render={
        <Link
          to="/apps/$name/volumes"
          params={{ name: appName }}
          search={{ mount: path }}
        />
      }
    >
      <ServerGlassIcon size="1.4em" aria-hidden="true" />
      {t('actions.addVolume', { path })}
    </Button>
  )
}

// ref: 28f42fd30f0e
