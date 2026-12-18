import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { MonitorGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { toast } from '@/components/ui/toast'
import { useUseOwnCertForDashboard } from '../../queries/tlsLibrary'

// DashboardCertAction serves one uploaded certificate on the dashboard host,
// with the host prefilled and a handshake check that rolls back on failure.
export function DashboardCertAction({
  certId,
  certName,
  suggestedDomain,
  variant = 'outline',
  label,
}: {
  certId: string
  certName: string
  suggestedDomain?: string
  variant?: 'outline' | 'default' | 'ghost'
  label?: string
}) {
  const { t } = useTranslation('ownCerts')
  const [open, setOpen] = useState(false)
  const [domain, setDomain] = useState(suggestedDomain ?? '')
  const use = useUseOwnCertForDashboard()
  return (
    <>
      <Button
        size="sm"
        variant={variant}
        writeAction
        aria-label={t('dashboard.assignLabel', { name: certName })}
        onClick={() => {
          setDomain(suggestedDomain ?? '')
          use.reset()
          setOpen(true)
        }}
      >
        <MonitorGlassIcon size="1.1em" aria-hidden="true" />
        <span className={label ? '' : 'hidden md:inline'}>
          {label ?? t('dashboard.assign')}
        </span>
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('dashboard.title', { name: certName })}
        description={t('dashboard.description')}
        confirmLabel={t('dashboard.confirm')}
        pendingLabel={t('dashboard.pending')}
        pending={use.isPending}
        error={use.error?.message ?? null}
        onConfirm={() => {
          use.mutate(
            { id: certId, domain: domain.trim() },
            {
              onSuccess: (res) => {
                setOpen(false)
                toast.add({
                  title: t('dashboard.done', {
                    name: res.cert_name,
                    domain: res.domain,
                  }),
                  type: 'success',
                })
              },
            },
          )
        }}
      >
        <div className="space-y-1.5">
          <Label htmlFor={`dash-host-${certId}`}>
            {t('dashboard.hostLabel')}
          </Label>
          <Input
            id={`dash-host-${certId}`}
            value={domain}
            placeholder={t('dashboard.hostPlaceholder')}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => {
              setDomain(e.target.value)
            }}
          />
          <p className="text-xs text-muted-foreground">
            {t('dashboard.hostHint')}
          </p>
        </div>
      </ConfirmDialog>
    </>
  )
}

// ref: 4d3e04e6051a
