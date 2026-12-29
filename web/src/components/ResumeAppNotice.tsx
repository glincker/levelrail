import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useResumeApp } from '../queries/appResume'

/** Lets a quarantined app start again, after pointing at what to fix first. */
export function ResumeAppNotice({ appName }: { appName: string }) {
  const { t } = useTranslation('appRows')
  const resume = useResumeApp(appName)

  return (
    <div className="mt-1 flex flex-wrap items-center gap-2 text-sm">
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={resume.isPending}
        onClick={() => {
          resume.mutate(undefined, {
            onSuccess: ({ resumed }) => {
              toast.add({
                title:
                  resumed > 0
                    ? t('resume.released', { total: resumed })
                    : t('resume.nothing'),
                type: 'success',
              })
            },
          })
        }}
      >
        {t('resume.button')}
      </Button>
      <span className="text-muted-foreground">{t('resume.fixFirst')}</span>
      <Link
        to="/apps/$name/logs"
        params={{ name: appName }}
        className="underline underline-offset-2"
      >
        {t('resume.logs')}
      </Link>
    </div>
  )
}

// ref: fe962d789a53
