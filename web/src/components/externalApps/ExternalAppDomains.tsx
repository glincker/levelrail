import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon } from '@thesvg/ui-react'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import type { ExternalApp } from '../../queries/externalApps'
import {
  StandaloneConfirmationError,
  useCreateStandaloneDomain,
  useStandaloneDomains,
} from '../../queries/standaloneDomains'
import {
  externalDomains,
  externalPorts,
  type ExternalPort,
} from './externalTargets'

function AddDomain({
  ports,
  onClose,
}: Readonly<{ ports: ExternalPort[]; onClose: () => void }>) {
  const { t } = useTranslation('externalApps')
  const create = useCreateStandaloneDomain()
  const [domain, setDomain] = useState('')
  const [target, setTarget] = useState(ports[0]?.target ?? '')
  // A private target is confirmed by pressing the button a second time.
  const confirm = create.error instanceof StandaloneConfirmationError
  return (
    <form
      className="space-y-3 text-sm"
      onSubmit={(e) => {
        e.preventDefault()
        create.mutate(
          { domain: domain.trim(), target, confirm },
          { onSuccess: onClose },
        )
      }}
    >
      <div className="space-y-1.5">
        <Label htmlFor="external-domain">{t('domain')}</Label>
        <Input
          id="external-domain"
          value={domain}
          placeholder="app.example.com" // i18n-ignore
          autoComplete="off"
          onChange={(e) => {
            setDomain(e.target.value)
            create.reset()
          }}
        />
      </div>
      <div className="space-y-1.5">
        <Label htmlFor="external-port">{t('port')}</Label>
        <NativeSelect
          id="external-port"
          value={target}
          onChange={(e) => {
            setTarget(e.target.value)
            create.reset()
          }}
        >
          {ports.map((p) => (
            <option key={p.target} value={p.target}>
              {`${p.container}:${p.containerPort}`}
            </option>
          ))}
        </NativeSelect>
      </div>
      <p className="text-muted-foreground">{t('domainNote')}</p>
      {create.error ? (
        <Banner
          variant={confirm ? 'warning' : 'critical'}
          title={create.error.message}
        />
      ) : null}
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('cancel')}
        </Button>
        <Button
          type="submit"
          disabled={domain.trim() === '' || create.isPending}
        >
          {confirm ? t('addAnyway') : t('addDomain')}
        </Button>
      </ModalFooter>
    </form>
  )
}

/** Domains that proxy to this app's ports. Adding one leaves the container alone. */
export function ExternalAppDomains({ app }: Readonly<{ app: ExternalApp }>) {
  const { t } = useTranslation('externalApps')
  const domains = externalDomains(app, useStandaloneDomains().data ?? [])
  const ports = externalPorts(app)
  const [open, setOpen] = useState(false)
  if (ports.length === 0 && domains.length === 0) return null
  return (
    <Card className="gap-3 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-base font-semibold">{t('domains')}</h2>
        {ports.length > 0 ? (
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              setOpen(true)
            }}
          >
            <GlobeGlassIcon size="1.4em" />
            {t('addDomain')}
          </Button>
        ) : null}
      </div>
      {domains.length > 0 ? (
        <ul className="space-y-1 text-sm">
          {domains.map((d) => (
            <li key={d.domain} className="flex flex-wrap items-center gap-2">
              <Link
                to="/domains/$domain"
                params={{ domain: d.domain }}
                search={{ app: d.scope }}
                className="font-medium break-all hover:underline"
              >
                {d.domain}
              </Link>
              <span className="font-mono break-all text-muted-foreground">
                {d.target.replace(/^container:/, '')}
              </span>
            </li>
          ))}
        </ul>
      ) : null}
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="sm"
        title={t('addDomain')}
      >
        {open ? (
          <AddDomain
            ports={ports}
            onClose={() => {
              setOpen(false)
            }}
          />
        ) : null}
      </ModalShell>
    </Card>
  )
}
