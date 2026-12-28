import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useMuteLogPattern, useNewLogPatterns } from '../../queries/logPatterns'
import { CreateLogAlertDialog } from '../CreateLogAlertDialog'

// The longest literal run of a template, so the alert search matches its variable parts too.
function alertPhrase(template: string): string {
  const chunk = template
    .split(/<[^>]*>/)
    .map((s) => s.replace(/"/g, '').trim())
    .sort((a, b) => b.length - a.length)[0]
  return chunk ? `"${chunk}"` : ''
}

// Errors that first appeared after the last deploy, with mute and alert actions.
export function NewPatterns({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('logPatterns')
  const { data } = useNewLogPatterns(appName)
  const mute = useMuteLogPattern(appName)
  const [alertFor, setAlertFor] = useState<string | null>(null)
  if (!data?.patterns.length) return null

  return (
    <section className="mb-3 space-y-2 rounded-lg border border-border p-4">
      <h3 className="text-sm font-medium">{t('title')}</h3>
      <ul className="space-y-2">
        {data.patterns.map((p) => (
          <li key={p.id} className="flex flex-wrap items-center gap-2">
            <span className="min-w-0 flex-1 font-mono text-xs break-all">
              {p.sample}
            </span>
            <span className="text-xs text-muted-foreground">
              {t('count', { count: p.count })}
            </span>
            <Button
              size="sm"
              variant="outline"
              onClick={() => setAlertFor(p.template)}
            >
              {t('alert')}
            </Button>
            <Button
              size="sm"
              variant="ghost"
              onClick={() =>
                mute.mutate(p.id, {
                  onError: (err: Error) =>
                    toast.add({
                      title: t('failed'),
                      description: err.message,
                      type: 'error',
                    }),
                })
              }
            >
              {t('mute')}
            </Button>
          </li>
        ))}
      </ul>
      {alertFor === null ? null : (
        <CreateLogAlertDialog
          appName={appName}
          open
          onOpenChange={(open) => (open ? undefined : setAlertFor(null))}
          defaults={{ query: alertPhrase(alertFor) }}
        />
      )}
    </section>
  )
}

// ref: 5786eab8667f
