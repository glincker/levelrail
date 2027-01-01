import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { apiRequest } from '@/lib/apiRequest'
import { useSetLogDrain, type LogDrainResource } from '@/queries/apps'
import { ActionError } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

type Drain = LogDrainResource & { username?: string }

/** The write only field that holds this drain's credential, if it has one. */
function credentialField(d: Drain) {
  if (d.type === 'splunk' || d.type === 'elasticsearch') return 'token'
  return d.type === 'http' && d.header_name ? 'header_value' : null
}

// What the person was shown; a new credential must not follow a changed destination.
const shown = (d: Drain) =>
  JSON.stringify([d.type, d.target, d.header_name ?? '', d.username ?? ''])

export function UpdateLogDrainDialog({
  app,
  onClose,
}: Readonly<{ app: string; onClose: () => void }>) {
  const { t } = useTranslation('statusFix')
  const [value, setValue] = useState('')
  const [changed, setChanged] = useState(false)
  const [checking, setChecking] = useState(false)
  const save = useSetLogDrain()
  const refresh = useRefreshFeed()
  const plan = useQuery({
    queryKey: ['apps', app, 'log-drain-credential'] as const,
    queryFn: ({ signal }) =>
      apiRequest<Drain>(`/api/v1/apps/${encodeURIComponent(app)}/log-drain`, {
        signal,
        fallbackMessage: 'fetch log drain failed',
      }),
    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: false,
  })
  const drain = plan.data
  const field = drain ? credentialField(drain) : null
  const pending = checking || save.isPending

  async function handleSave() {
    if (!drain || !field || !value) return
    setChecking(true)
    const now = await plan.refetch()
    setChecking(false)
    if (!now.data || now.isError) return
    if (shown(now.data) !== shown(drain)) {
      setChanged(true)
      return
    }
    save.mutate(
      {
        name: app,
        drain: {
          [field]: value,
          expected_type: drain.type,
          expected_target: drain.target,
        },
      },
      {
        onSuccess: () => {
          setValue('')
          toast.add({ title: t('drainCredential.saved'), type: 'success' })
          refresh()
          onClose()
        },
      },
    )
  }

  return (
    <ModalShell
      open
      size="sm"
      keepOpenOnOutsidePress
      focusBody
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      title={t('drainCredential.title', { name: app })}
    >
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          void handleSave()
        }}
      >
        {drain ? (
          <dl className="space-y-1 text-xs text-muted-foreground wrap-anywhere">
            <div>
              {t('drainCredential.destination', {
                type: drain.type,
                target: drain.target,
              })}
            </div>
            {drain.header_name ? (
              <div>
                {t('drainCredential.header', { name: drain.header_name })}
              </div>
            ) : null}
            {drain.username ? (
              <div>{t('drainCredential.user', { name: drain.username })}</div>
            ) : null}
          </dl>
        ) : null}
        {drain && !field ? <p>{t('drainCredential.none')}</p> : null}
        {field ? (
          <>
            <p>{t('drainCredential.replaces')}</p>
            <Field>
              <FieldLabel htmlFor="drain-credential">
                {t('drainCredential.field')}
              </FieldLabel>
              <Input
                id="drain-credential"
                type="password"
                autoComplete="off"
                value={value}
                onChange={(e) => {
                  setValue(e.target.value)
                }}
                disabled={pending}
              />
            </Field>
          </>
        ) : null}
        {changed ? (
          <p role="alert" className="text-xs text-destructive">
            {t('drainCredential.changed')}
          </p>
        ) : null}
        <ActionError error={plan.error ?? save.error} />
        <ModalFooter>
          {field ? (
            <Button type="submit" size="sm" disabled={pending || !value}>
              {t('drainCredential.save')}
            </Button>
          ) : null}
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 2ff7f90e28b3
