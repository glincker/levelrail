import { useRef, useState, type ChangeEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { DownloadGlassIcon, UploadGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { useAbilities } from '@/hooks/useAbilities'
import {
  RedirectApplyError,
  useApplyRedirects,
  useExportRedirects,
  usePreviewRedirects,
} from '../../queries/redirectCsv'

// CSV export and previewed import of domain redirects, for the domains toolbar.
export function RedirectsCsvTools() {
  const { t } = useTranslation('redirectCsv')
  const { can } = useAbilities()
  const allowed = can('deploy')
  const fileRef = useRef<HTMLInputElement>(null)
  const [open, setOpen] = useState(false)
  const exp = useExportRedirects()
  const preview = usePreviewRedirects()
  const apply = useApplyRedirects()

  const plan = preview.data
  const changes = plan?.rows.filter((r) => r.action !== 'unchanged').length ?? 0
  const blocked = (plan?.problems.length ?? 0) > 0

  const change = (next: boolean) => {
    setOpen(next)
    exp.reset()
    preview.reset()
    apply.reset()
  }
  const onFile = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    apply.reset()
    preview.mutate(file)
  }
  const failure = exp.error ?? preview.error

  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => change(true)}
      >
        {t('open')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={change}
        size="lg"
        title={t('title')}
        subtitle={t('description')}
      >
        <div className="space-y-3">
          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={exp.isPending}
              onClick={() => exp.mutate()}
            >
              <DownloadGlassIcon size="1.4em" aria-hidden="true" />
              {exp.isPending ? t('exporting') : t('export')}
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={preview.isPending || apply.isPending}
              onClick={() => fileRef.current?.click()}
            >
              <UploadGlassIcon size="1.4em" aria-hidden="true" />
              {preview.isPending ? t('reading') : t('choose')}
            </Button>
            <input
              ref={fileRef}
              type="file"
              accept=".csv,text/csv"
              className="sr-only"
              aria-label={t('choose')}
              tabIndex={-1}
              onChange={onFile}
            />
          </div>
          <div aria-live="polite" className="space-y-3 text-sm">
            {exp.data !== undefined ? (
              <p>{t('exported', { count: exp.data })}</p>
            ) : null}
            {failure ? (
              <p role="alert" className="text-destructive">
                {failure.message}
              </p>
            ) : null}
            {blocked ? (
              <div role="alert" className="space-y-1 text-destructive">
                <p>{t('blocked')}</p>
                <ul className="list-disc pl-5">
                  {plan?.problems.map((p) => (
                    <li key={`${p.line}:${p.code}`}>
                      {t(`problem.${p.code}`, { ...p.values, line: p.line })}
                    </li>
                  ))}
                </ul>
              </div>
            ) : null}
            {plan && plan.rows.length > 0 ? (
              <div className="overflow-x-auto">
                <table aria-label={t('tableLabel')} className="w-full">
                  <thead>
                    <tr className="text-left text-xs text-muted-foreground">
                      <th className="py-1 pr-3 font-normal">{t('line')}</th>
                      <th className="py-1 pr-3 font-normal">{t('change')}</th>
                      <th className="py-1 pr-3 font-normal">{t('domain')}</th>
                      <th className="py-1 pr-3 font-normal">{t('target')}</th>
                      <th className="py-1 font-normal">{t('status')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {plan.rows.map((r) => (
                      <tr key={r.line} className="border-t border-border">
                        <td className="py-1 pr-3">{r.line}</td>
                        <td className="py-1 pr-3">{t(`action.${r.action}`)}</td>
                        <td className="py-1 pr-3 font-mono text-xs break-all">
                          {r.domain}
                        </td>
                        <td className="py-1 pr-3 font-mono text-xs break-all">
                          {r.target}
                        </td>
                        <td className="py-1">{r.status}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : null}
            {plan && !blocked && changes === 0 ? <p>{t('nothing')}</p> : null}
            {apply.data !== undefined ? (
              <p>{t('applied', { count: apply.data })}</p>
            ) : null}
            {apply.error ? (
              <p role="alert" className="text-destructive">
                {apply.error instanceof RedirectApplyError
                  ? t('applyFailed', {
                      line: apply.error.line,
                      applied: apply.error.applied,
                      message: apply.error.message,
                    })
                  : apply.error.message}
              </p>
            ) : null}
            {plan && !allowed ? <p>{t('needDeploy')}</p> : null}
          </div>
        </div>
        <ModalFooter>
          <Button
            type="button"
            size="sm"
            disabled={
              !allowed ||
              !plan ||
              blocked ||
              changes === 0 ||
              apply.isPending ||
              apply.data !== undefined
            }
            onClick={() => {
              if (plan) apply.mutate(plan.rows)
            }}
          >
            {apply.isPending ? t('applying') : t('apply', { count: changes })}
          </Button>
        </ModalFooter>
      </ModalShell>
    </>
  )
}

// ref: 5df1d5f6f250
