import { BoxGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { toast } from '@/components/ui/toast'
import {
  useBaseImage,
  useCheckBaseImage,
  useRebuildBaseImage,
  type BaseImage,
} from '../queries/baseImage'
import { BaseImageAutoRebuild } from './BaseImageAutoRebuild'
import { WeeklyRebuild } from './WeeklyRebuild'
import { BrandIcon, isBrandIconName } from './BrandIcon'

// Official image names that differ from the mark's name.
const BRAND_ALIASES: Record<string, string> = {
  golang: 'go',
  openjdk: 'java',
  'eclipse-temurin': 'java',
  amazoncorretto: 'java',
  mongo: 'mongodb',
}

function brandOf(ref: string) {
  const repo = (ref.split('@')[0] ?? ref).replace(/:[^/:]*$/, '')
  if (repo.startsWith('mcr.microsoft.com/dotnet/')) return 'dotnet'
  const base = repo.slice(repo.lastIndexOf('/') + 1)
  return BRAND_ALIASES[base] ?? base
}

function stateKey(img: BaseImage) {
  if (img.error === 'rate_limited') return 'state.rateLimited'
  if (img.error === 'no_access') return 'state.noAccess'
  if (img.error) return 'state.unreachable'
  if (!img.checked_at) return 'state.unchecked'
  if (img.security_fix) return 'state.securityFix'
  return img.updated ? 'state.updated' : 'state.current'
}

const REASONS = {
  no_git_source: 'reason.noGitSource',
  unsupported_source: 'reason.unsupportedSource',
  no_commit: 'reason.noCommit',
  deploy_pending: 'reason.deployPending',
  protected: 'reason.protected',
  no_builder: 'reason.noBuilder',
} as const

function Row({ image }: { image: BaseImage }) {
  const { t } = useTranslation('baseImage')
  const brand = brandOf(image.ref)
  const before = image.current_findings
  const after = image.new_findings
  return (
    <li className="flex items-start gap-2">
      {isBrandIconName(brand) ? (
        <BrandIcon name={brand} className="mt-0.5 size-4 shrink-0" />
      ) : (
        <BoxGlassIcon
          aria-hidden="true"
          className="mt-0.5 size-4 shrink-0 text-muted-foreground"
        />
      )}
      <div className="min-w-0">
        <p className="break-all font-mono text-xs">{image.ref}</p>
        <p
          className={
            image.updated
              ? 'font-medium text-amber-700 dark:text-amber-400'
              : 'text-muted-foreground'
          }
        >
          {t(stateKey(image))}
        </p>
        {before && after ? (
          <p className="text-xs text-muted-foreground">
            {t('findings', {
              critical: before.critical,
              newCritical: after.critical,
              high: before.high,
              newHigh: after.high,
            })}
          </p>
        ) : null}
      </div>
    </li>
  )
}

// AppBaseImageCard offers a rebuild when a base image tag moved.
export function AppBaseImageCard({ appName }: { appName: string }) {
  const { t } = useTranslation('baseImage')
  const status = useBaseImage(appName)
  const check = useCheckBaseImage(appName)
  const rebuild = useRebuildBaseImage(appName)
  const data = status.data
  if (!data?.images) return null

  const reason =
    data.update_available && data.rebuild.reason
      ? REASONS[data.rebuild.reason as keyof typeof REASONS]
      : undefined
  const failed = (error: Error) =>
    toast.add({
      title: t('failed'),
      description: error.message,
      type: 'error',
    })

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        {data.recorded ? (
          <ul className="space-y-2">
            {data.images.map((image) => (
              <Row key={image.ref} image={image} />
            ))}
          </ul>
        ) : (
          <p className="text-muted-foreground">{t('none')}</p>
        )}
        {data.check_enabled ? null : (
          <p className="text-muted-foreground">{t('scheduleOff')}</p>
        )}
        {reason ? <p className="text-muted-foreground">{t(reason)}</p> : null}
        {data.recorded ? (
          <div className="flex flex-wrap gap-2">
            {data.rebuild.available ? (
              <Button
                size="sm"
                disabled={rebuild.isPending}
                onClick={() =>
                  rebuild.mutate(undefined, {
                    onSuccess: () =>
                      toast.add({ title: t('queued'), type: 'success' }),
                    onError: failed,
                  })
                }
              >
                {t('rebuild')}
              </Button>
            ) : null}
            <Button
              size="sm"
              variant="outline"
              disabled={check.isPending}
              onClick={() => check.mutate(undefined, { onError: failed })}
            >
              {t('check')}
            </Button>
          </div>
        ) : null}
        <BaseImageAutoRebuild appName={appName} />
        <WeeklyRebuild appName={appName} />
      </CardContent>
    </Card>
  )
}

// ref: cd45f52e208c
