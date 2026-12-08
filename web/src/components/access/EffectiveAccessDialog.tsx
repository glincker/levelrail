import { Fragment } from 'react'
import { useTranslation } from 'react-i18next'
import { CheckGlassIcon } from '@thesvg/ui-react'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import type { EffectiveAccess } from '../../queries/effectiveAccess'

// Same order the API evaluates, so columns match the server matrix.
const ABILITIES = [
  'read',
  'deploy',
  'write',
  'read_sensitive',
  'write_sensitive',
] as const

function Cell({
  allowed,
  reason,
  label,
}: {
  allowed: boolean
  reason: string
  label: string
}) {
  const { t } = useTranslation('teams')
  return (
    <td
      className="px-2 py-1 text-center"
      title={allowed ? undefined : reason || undefined}
    >
      {allowed ? (
        <CheckGlassIcon
          size="1.2em"
          className="mx-auto text-tone-success"
          aria-label={t('access.allowed', { ability: label })}
        />
      ) : (
        <span
          className="text-xs text-muted-foreground"
          aria-label={t('access.denied', { ability: label })}
        >
          {t('access.no')}
        </span>
      )}
    </td>
  )
}

export function EffectiveAccessDialog({
  open,
  onOpenChange,
  name,
  data,
  loading,
  error,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  name: string
  data?: EffectiveAccess
  loading: boolean
  error?: string
}) {
  const { t } = useTranslation('teams')
  const projects = data?.projects ?? []
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t('access.title', { name })}</DialogTitle>
          <DialogDescription>{t('access.hint')}</DialogDescription>
        </DialogHeader>
        {loading ? (
          <p className="text-sm text-muted-foreground">{t('access.loading')}</p>
        ) : error ? (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        ) : projects.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('access.empty')}</p>
        ) : (
          <div className="max-h-[60vh] overflow-auto">
            <table className="w-full text-sm">
              <thead>
                <tr className="border-b border-border text-xs text-muted-foreground">
                  <th scope="col" className="px-2 py-1 text-left font-medium">
                    {t('access.resource')}
                  </th>
                  {ABILITIES.map((a) => (
                    <th
                      key={a}
                      scope="col"
                      className="px-2 py-1 text-center font-medium"
                    >
                      {t(`access.abilities.${a}`)}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {projects.map((p) => (
                  <Fragment key={p.id}>
                    <tr className="border-b border-border/60 bg-muted/30">
                      <th scope="row" className="px-2 py-1 text-left">
                        <span className="font-medium">{p.name}</span>
                        {p.role ? (
                          <span className="ml-2 text-xs text-muted-foreground">
                            {p.role}
                          </span>
                        ) : null}
                      </th>
                      {ABILITIES.map((a) => (
                        <Cell
                          key={a}
                          allowed={p.abilities.includes(a)}
                          reason={p.why}
                          label={t(`access.abilities.${a}`)}
                        />
                      ))}
                    </tr>
                    {p.apps.map((app) => (
                      <tr key={app.name} className="border-b border-border/40">
                        <th
                          scope="row"
                          className="px-2 py-1 pl-5 text-left font-mono text-xs font-normal"
                        >
                          {app.name}
                        </th>
                        {ABILITIES.map((a) => (
                          <Cell
                            key={a}
                            allowed={app.abilities.includes(a)}
                            reason={
                              app.denied.find((d) => d.ability === a)?.reason ??
                              ''
                            }
                            label={t(`access.abilities.${a}`)}
                          />
                        ))}
                      </tr>
                    ))}
                  </Fragment>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}

// ref: 3242db03e581
