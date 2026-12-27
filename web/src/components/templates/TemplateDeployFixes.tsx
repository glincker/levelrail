import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { RotateCwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useRestartApp } from '../../queries/apps'

/** Next steps for a service that failed to start: diagnose it or restart it. */
export function TemplateDeployFixes({
  name,
  onNavigate,
}: Readonly<{ name: string; onNavigate: () => void }>) {
  const { t } = useTranslation('liftInstall')
  const restart = useRestartApp()
  return (
    <span className="mt-2 flex flex-wrap items-center gap-2">
      <Button
        type="button"
        size="sm"
        render={
          <Link
            to="/apps/$name/overview"
            params={{ name }}
            onClick={onNavigate}
          />
        }
        nativeButton={false}
      >
        {t('diagnose')}
      </Button>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={restart.isPending}
        onClick={() => {
          restart.mutate(name)
        }}
      >
        <RotateCwGlassIcon className="size-4" aria-hidden="true" />
        {t('restart')}
      </Button>
      {restart.isSuccess ? <span>{t('restarted')}</span> : null}
      {restart.isError ? (
        <span className="text-destructive">{restart.error.message}</span>
      ) : null}
    </span>
  )
}

// ref: b9be6d79eda2
