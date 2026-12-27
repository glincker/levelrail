import { useTranslation } from 'react-i18next'
import { buttonVariants } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import {
  useExternalAppVolumes,
  type ExternalApp,
} from '../../queries/externalApps'
import { useStandaloneDomains } from '../../queries/standaloneDomains'
import { externalDomains, externalPorts } from './externalTargets'

/** What is still worth doing for an app another tool runs, and what will not happen. */
export function ExternalAppNextSteps({ app }: Readonly<{ app: ExternalApp }>) {
  const { t } = useTranslation('externalNext')
  const domains = externalDomains(app, useStandaloneDomains().data ?? [])
  const volumes = (useExternalAppVolumes(app.name).data ?? []).filter(
    (v) => !v.skipped,
  )
  const steps: { key: 'domain' | 'backup'; href: string }[] = []
  if (externalPorts(app).length > 0 && domains.length === 0)
    steps.push({ key: 'domain', href: '#external-domains' })
  if (
    volumes.length > 0 &&
    !volumes.some((v) => v.backups.some((b) => b.status === 'succeeded'))
  )
    steps.push({ key: 'backup', href: '#external-backups' })
  return (
    <Card className="gap-3 p-4 text-sm">
      <h2 className="text-base font-semibold">{t('title')}</h2>
      {steps.length > 0 ? (
        <ul className="space-y-2">
          {steps.map((s) => (
            <li
              key={s.key}
              className="flex flex-wrap items-center justify-between gap-2"
            >
              <span>{t(`${s.key}.why`)}</span>
              <a
                href={s.href}
                className={buttonVariants({ size: 'sm', variant: 'outline' })}
              >
                {t(`${s.key}.action`)}
              </a>
            </li>
          ))}
        </ul>
      ) : null}
      <div>
        <h3 className="font-medium">{t('wontTitle')}</h3>
        <ul className="list-disc ps-5 text-muted-foreground">
          <li>{t('wont.containers')}</li>
          <li>{t('wont.deploys')}</li>
          <li>{t('wont.data')}</li>
        </ul>
      </div>
    </Card>
  )
}

// ref: bd2f7bea9870
