import { useTranslation } from 'react-i18next'
import type { DeployCompare } from '../types/deployCompare'
import { formatBytes } from '../lib/format'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'

function signedBytes(delta: number): string {
  const sign = delta > 0 ? '+' : delta < 0 ? '-' : ''
  return `${sign}${formatBytes(Math.abs(delta))}`
}

// DeployWhatChanged lists what moved between two deploys beyond config: packages, image size and migration hints.
export function DeployWhatChanged({ compare }: { compare: DeployCompare }) {
  const { t } = useTranslation('deploys')
  const { packages, image_size: size } = compare
  const migrations = compare.migrations ?? []
  const hasSize = Boolean(size && !size.note)
  if (!packages && !size && migrations.length === 0) return null

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('whatChanged.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        {packages ? (
          <div className="space-y-1">
            <p className="font-medium">{t('whatChanged.packages')}</p>
            {packages.state === 'ok' ? (
              <>
                <p className="text-muted-foreground">
                  {t('whatChanged.packagesSummary', {
                    added: packages.added.length,
                    removed: packages.removed.length,
                    changed: packages.changed.length,
                  })}
                </p>
                <ul className="space-y-0.5 font-mono text-xs">
                  {packages.added.map((p) => (
                    <li key={`a-${p.name}-${p.version}`}>
                      + {p.name} {p.version}
                    </li>
                  ))}
                  {packages.removed.map((p) => (
                    <li key={`r-${p.name}-${p.version}`}>
                      - {p.name} {p.version}
                    </li>
                  ))}
                  {packages.changed.map((p) => (
                    <li key={`c-${p.name}`}>
                      ~ {p.name} {p.from} {'->'} {p.to}
                    </li>
                  ))}
                </ul>
                {packages.truncated ? (
                  <p className="text-xs text-muted-foreground">
                    {t('whatChanged.packagesCut')}
                  </p>
                ) : null}
              </>
            ) : (
              <p className="text-muted-foreground">{packages.note}</p>
            )}
          </div>
        ) : null}

        {size ? (
          <div className="space-y-1">
            <p className="font-medium">{t('whatChanged.imageSize')}</p>
            <p className="text-muted-foreground">
              {hasSize
                ? t('whatChanged.imageSizeValue', {
                    from: formatBytes(size.from_bytes),
                    to: formatBytes(size.to_bytes),
                    delta: signedBytes(size.delta_bytes),
                  })
                : size.note}
            </p>
          </div>
        ) : null}

        {migrations.length > 0 ? (
          <div className="space-y-1">
            <p className="font-medium">{t('whatChanged.migrations')}</p>
            <ul className="list-disc space-y-0.5 pl-5 text-muted-foreground">
              {migrations.map((m) => (
                <li key={m}>{m}</li>
              ))}
            </ul>
          </div>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: f3b15eeddeb8
