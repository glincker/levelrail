import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Field, FieldLabel } from '@/components/ui/field'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '@/hooks/useAbilities'
import { PresetCards } from '../schedule/PresetCards'
import {
  useEndMaintenance,
  useExtendMaintenance,
  type ChangedMaintenance,
  type ScheduledMaintenance,
} from '../../queries/scheduledMaintenance'

const EXTEND_MINUTES = [30, 60, 120]
const DEFAULT_MINUTES = 30

type OpenDialog = 'extend' | 'end' | null

/** Extend and End now for a window that is not over and not owned by domain maintenance. */
export function WindowActions({
  window: win,
}: {
  window: ScheduledMaintenance
}) {
  const { t, i18n } = useTranslation('maintenance')
  const { can } = useAbilities()
  const extend = useExtendMaintenance()
  const end = useEndMaintenance()
  const [open, setOpen] = useState<OpenDialog>(null)
  const [minutes, setMinutes] = useState(DEFAULT_MINUTES)
  const [notify, setNotify] = useState(false)

  if (
    !can('write:sensitive') ||
    win.state === 'ended' ||
    win.ongoing ||
    win.linked_domain
  ) {
    return null
  }

  const fmt = new Intl.DateTimeFormat(i18n.language, {
    dateStyle: 'medium',
    timeStyle: 'short',
  })
  const endAfter = (add: number) =>
    new Date(new Date(win.ends_at).getTime() + add * 60_000)

  function show(next: OpenDialog) {
    setOpen(next)
    setMinutes(DEFAULT_MINUTES)
    setNotify(false)
    extend.reset()
    end.reset()
  }

  function done(title: string, changed: ChangedMaintenance) {
    setOpen(null)
    const undelivered =
      changed.notice === 'failed' || changed.notice === 'no_channels'
    toast.add({
      title: undelivered ? `${title} ${t('actions.noticeNotSent')}` : title,
      type: undelivered ? 'warning' : 'success',
    })
  }

  const notifySwitch = (id: string) => (
    <Field orientation="horizontal">
      <Switch id={id} checked={notify} onCheckedChange={setNotify} />
      <FieldLabel htmlFor={id}>{t('actions.notify')}</FieldLabel>
    </Field>
  )

  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => {
          show('extend')
        }}
      >
        {t('actions.extend')}
      </Button>
      {win.state === 'active' ? (
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            show('end')
          }}
        >
          {t('actions.end')}
        </Button>
      ) : null}
      <ModalShell
        open={open === 'extend'}
        onOpenChange={(next) => {
          if (!next) setOpen(null)
        }}
        size="sm"
        title={t('actions.extendTitle', { title: win.title })}
        focusBody
      >
        <div className="grid gap-4">
          <PresetCards
            ariaLabel={t('actions.extendBy')}
            value={String(minutes)}
            onChange={(id) => {
              setMinutes(Number(id))
            }}
            className="grid-cols-3 sm:grid-cols-3 lg:grid-cols-3"
            cards={EXTEND_MINUTES.map((m) => ({
              id: String(m),
              label: t('actions.minutes', { total: m }),
              caption: fmt.format(endAfter(m)),
            }))}
          />
          {win.freeze || win.silence_alerts ? (
            <p className="text-sm text-muted-foreground">
              {win.freeze ? t('actions.extendFreeze') : null}{' '}
              {win.silence_alerts ? t('actions.extendQuiet') : null}
            </p>
          ) : null}
          {notifySwitch(`mw-extend-notify-${win.id}`)}
          {extend.isError ? (
            <Alert variant="destructive">
              <AlertDescription>{extend.error.message}</AlertDescription>
            </Alert>
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                setOpen(null)
              }}
            >
              {t('form.cancel')}
            </Button>
            <Button
              type="button"
              disabled={extend.isPending}
              onClick={() => {
                extend.mutate(
                  {
                    id: win.id,
                    ends_at: endAfter(minutes).toISOString(),
                    notify,
                  },
                  {
                    onSuccess: (changed) => {
                      done(t('actions.extended'), changed)
                    },
                  },
                )
              }}
            >
              {t('actions.extend')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
      <ConfirmDialog
        open={open === 'end'}
        onOpenChange={(next) => {
          if (!next) setOpen(null)
        }}
        title={t('actions.endTitle', { title: win.title })}
        consequences={[
          ...(win.silence_alerts ? [t('actions.endQuiet')] : []),
          ...(win.freeze ? [t('actions.endFreeze')] : []),
          t('actions.endHistory'),
        ]}
        confirmLabel={t('actions.end')}
        pending={end.isPending}
        error={end.error?.message ?? null}
        onConfirm={() => {
          end.mutate(
            { id: win.id, notify },
            {
              onSuccess: (changed) => {
                done(t('actions.ended'), changed)
              },
            },
          )
        }}
      >
        {notifySwitch(`mw-end-notify-${win.id}`)}
      </ConfirmDialog>
    </>
  )
}

// ref: 0d60d7d7b0d9
