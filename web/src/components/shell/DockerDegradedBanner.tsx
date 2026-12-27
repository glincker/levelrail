import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { BrandIcon } from '@/components/BrandIcon'
import { HelpLink } from '@/components/HelpLink'
import type { useDockerDegraded } from './useDockerDegraded'
import { ShellNotice } from './banners/ShellNotice'

export function DockerDegradedBanner({
  state,
}: {
  state: ReturnType<typeof useDockerDegraded>
}) {
  const { t } = useTranslation('images')
  if (!state.visible) return null
  return (
    <ShellNotice
      kind="docker"
      tone="danger"
      icon={<BrandIcon name="docker" className="size-5 shrink-0" />}
      text={t('dockerDegraded.message')}
      dismissLabel={t('dockerDegraded.dismiss')}
      onDismiss={state.dismiss}
      action={
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="shrink-0"
          disabled={state.checking}
          onClick={state.recheck}
        >
          {state.checking
            ? t('dockerDegraded.rechecking')
            : t('dockerDegraded.recheck')}
        </Button>
      }
      details={
        <div className="flex flex-wrap items-center gap-2">
          <Button size="sm" variant="outline" render={<Link to="/images" />}>
            {t('dockerDegraded.details')}
          </Button>
          <HelpLink
            path="/troubleshooting"
            label={t('dockerDegraded.guide')}
            variant="inline"
            className="text-xs"
          />
        </div>
      }
    />
  )
}
