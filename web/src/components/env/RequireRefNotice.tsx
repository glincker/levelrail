import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useCanWriteSensitive } from '../../hooks/useCanWriteSensitive'
import { useConvertToSecret } from '../../queries/envProtection'
import type { AppDetail } from '../../types/appDetail'

type WithWarnings = AppDetail & { require_ref_warnings?: string[] }

// Each server warning starts with the variable name.
export function RequireRefNotice({ app }: Readonly<{ app: WithWarnings }>) {
  const { t } = useTranslation('envEditor')
  const canWrite = useCanWriteSensitive()
  const convert = useConvertToSecret(app.name)
  const [key, setKey] = useState<string | null>(null)
  const warnings = app.require_ref_warnings ?? []
  if (warnings.length === 0) return null

  return (
    <Alert variant="warning" role="status">
      <AlertDescription className="space-y-2">
        <p className="font-medium">{t('requireRef.title')}</p>
        <ul className="space-y-2">
          {warnings.map((w) => {
            const name = w.split(' ')[0] ?? w
            // Only a plain variable can be converted in place.
            const plain = Object.hasOwn(app.env ?? {}, name)
            return (
              <li key={w} className="flex flex-wrap items-center gap-2">
                <span className="min-w-0 flex-1 wrap-anywhere">{w}</span>
                {canWrite && plain ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    aria-label={t('requireRef.makeFor', { key: name })}
                    onClick={() => {
                      convert.reset()
                      setKey(name)
                    }}
                  >
                    {t('requireRef.make')}
                  </Button>
                ) : null}
              </li>
            )
          })}
        </ul>
      </AlertDescription>
      <ConfirmDialog
        open={key !== null}
        onOpenChange={(open) => {
          if (!open) setKey(null)
        }}
        title={t('convert.title', { key: key ?? '' })}
        description={t('convert.description')}
        consequences={[t('convert.consequence')]}
        confirmLabel={t('convert.confirm')}
        pendingLabel={t('convert.pending')}
        pending={convert.isPending}
        error={convert.error ? convert.error.message : null}
        onConfirm={() => {
          if (!key) return
          convert.mutate(key, {
            onSuccess: () => {
              setKey(null)
              toast.add({
                title: t('convert.done', { key }),
                type: 'success',
              })
            },
          })
        }}
      />
    </Alert>
  )
}

// ref: be3a363721c1
