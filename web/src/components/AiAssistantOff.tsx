import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { BotGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '../hooks/useIsRoot'
import { useSetBetaFeature } from '../queries/resourceAdvisor'

const POINTS = ['reads', 'confirms', 'key'] as const

/** AiAssistantOff explains the assistant and lets an admin switch it on in place. */
export function AiAssistantOff() {
  const { t } = useTranslation('aiAssistant')
  const isRoot = useIsRoot()
  const setFeature = useSetBetaFeature()

  const enable = () => {
    setFeature.mutate(
      { feature: 'ai-chat', enabled: true },
      {
        onSuccess: () => {
          toast.add({ title: t('off.enabled'), type: 'success' })
        },
        onError: (err) => {
          toast.add({
            title: t('off.error', { message: err.message }),
            type: 'error',
          })
        },
      },
    )
  }

  return (
    <section
      aria-labelledby="ai-off-title"
      className="flex flex-wrap items-start gap-4 rounded-lg border border-border p-4"
    >
      <BotGlassIcon className="size-8 shrink-0" aria-hidden="true" />
      <div className="min-w-0 flex-1 basis-64 space-y-2">
        <h2 id="ai-off-title" className="text-sm font-medium">
          {t('off.title')}
        </h2>
        <ul className="list-disc space-y-1 pl-4 text-sm text-muted-foreground">
          {POINTS.map((p) => (
            <li key={p}>{t(`off.points.${p}`)}</li>
          ))}
        </ul>
        {isRoot ? null : (
          <p className="text-sm text-muted-foreground">{t('off.askAdmin')}</p>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {isRoot ? (
          <Button
            type="button"
            size="sm"
            disabled={setFeature.isPending}
            onClick={enable}
          >
            {setFeature.isPending ? t('off.enabling') : t('off.enable')}
          </Button>
        ) : null}
        <Link
          to="/settings/agents"
          className={buttonVariants({ size: 'sm', variant: 'outline' })}
        >
          {t('off.agents')}
        </Link>
      </div>
    </section>
  )
}

// ref: 077fcfd5d983
