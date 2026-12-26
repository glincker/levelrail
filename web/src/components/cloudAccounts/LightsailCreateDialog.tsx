import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { messageOf } from '../../lib/cloudAwsServices'
import {
  useCreateLightsailInstance,
  useLightsailBlueprints,
  useLightsailBundles,
  useLightsailRegions,
} from '../../queries/cloudLightsailCreate'

function Pick({
  label,
  value,
  onChange,
  children,
}: Readonly<{
  label: string
  value: string
  onChange: (v: string) => void
  children: ReactNode
}>) {
  return (
    <NativeSelect
      className="w-full"
      aria-label={label}
      value={value}
      onChange={(e) => {
        onChange(e.target.value)
      }}
    >
      <option value="">{label}</option>
      {children}
    </NativeSelect>
  )
}

function CreateForm({
  id,
  onClose,
}: Readonly<{ id: string; onClose: () => void }>) {
  const { t } = useTranslation('cloudProvider')
  const [name, setName] = useState('')
  const [region, setRegion] = useState('')
  const [zone, setZone] = useState('')
  const [blueprint, setBlueprint] = useState('')
  const [bundle, setBundle] = useState('')
  // Holds what was agreed to, so any change asks again.
  const [agreed, setAgreed] = useState('')
  const regions = useLightsailRegions(id, true)
  const bundles = useLightsailBundles(id, region)
  const blueprints = useLightsailBlueprints(id, region)
  const create = useCreateLightsailInstance(id)

  const chosen = bundles.data?.find((b) => b.id === bundle && b.allowed)
  const price =
    chosen && chosen.price_usd > 0 ? chosen.price_usd.toFixed(2) : null
  const terms = [name.trim(), region, zone, blueprint, bundle, price].join('|')
  const confirmed = agreed === terms
  const ready = Boolean(name.trim() && zone && blueprint && price)
  const loadError = regions.error ?? bundles.error ?? blueprints.error

  if (create.isSuccess) {
    return (
      <div className="space-y-3">
        <p role="status">{t('lightsailCreate.started', { name })}</p>
        <ModalFooter>
          <Button size="sm" onClick={onClose}>
            {t('lightsailCreate.close')}
          </Button>
        </ModalFooter>
      </div>
    )
  }

  return (
    <form
      className="space-y-3"
      onSubmit={(e) => {
        e.preventDefault()
        if (!ready || !confirmed || create.isPending) return
        setAgreed('')
        create.mutate({
          region,
          name: name.trim(),
          availability_zone: zone,
          blueprint_id: blueprint,
          bundle_id: bundle,
        })
      }}
    >
      <Input
        value={name}
        aria-label={t('lightsailCreate.name')}
        placeholder={t('lightsailCreate.name')}
        onChange={(e) => {
          setName(e.target.value)
        }}
      />
      <Pick
        label={t('lightsailCreate.region')}
        value={region}
        onChange={(v) => {
          setRegion(v)
          setZone('')
          setBlueprint('')
          setBundle('')
        }}
      >
        {(regions.data ?? []).map((r) => (
          <option key={r.name} value={r.name}>
            {r.display_name || r.name}
          </option>
        ))}
      </Pick>
      <Pick label={t('lightsailCreate.zone')} value={zone} onChange={setZone}>
        {(regions.data?.find((r) => r.name === region)?.zones ?? []).map(
          (z) => (
            <option key={z} value={z}>
              {z}
            </option>
          ),
        )}
      </Pick>
      <Pick
        label={t('lightsailCreate.blueprint')}
        value={blueprint}
        onChange={setBlueprint}
      >
        {(blueprints.data ?? []).map((b) => (
          <option key={b.id} value={b.id}>
            {b.name} {b.version}
          </option>
        ))}
      </Pick>
      <Pick
        label={t('lightsailCreate.bundle')}
        value={bundle}
        onChange={setBundle}
      >
        {(bundles.data ?? []).map((b) => (
          <option key={b.id} value={b.id} disabled={!b.allowed}>
            {t(
              b.allowed
                ? 'lightsailCreate.bundleOption'
                : 'lightsailCreate.bundleBlocked',
              {
                name: b.name,
                cpus: b.cpus,
                ram: b.ram_gb,
                disk: b.disk_gb,
                usd: b.price_usd.toFixed(2),
              },
            )}
          </option>
        ))}
      </Pick>
      {loadError ? (
        <p role="alert" className="text-sm text-destructive">
          {messageOf(loadError)}
        </p>
      ) : null}
      {price ? (
        <>
          <p className="text-sm font-semibold">
            {t('lightsailCreate.price', { usd: price })}
          </p>
          <label className="flex items-center gap-2 text-sm">
            <Checkbox
              checked={confirmed}
              onCheckedChange={(v) => {
                setAgreed(v === true ? terms : '')
              }}
            />
            {t('lightsailCreate.confirm', { usd: price })}
          </label>
        </>
      ) : null}
      {create.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {messageOf(create.error)}
        </p>
      ) : null}
      <ModalFooter>
        <Button
          type="submit"
          size="sm"
          disabled={!ready || !confirmed || create.isPending}
        >
          {t('lightsailCreate.submit')}
        </Button>
      </ModalFooter>
    </form>
  )
}

export function LightsailCreateDialog({ id }: Readonly<{ id: string }>) {
  const { t } = useTranslation('cloudProvider')
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('lightsailCreate.open')}
      </Button>
      {open ? (
        <ModalShell
          open
          onOpenChange={setOpen}
          size="md"
          keepOpenOnOutsidePress
          title={t('lightsailCreate.title')}
        >
          <CreateForm
            id={id}
            onClose={() => {
              setOpen(false)
            }}
          />
        </ModalShell>
      ) : null}
    </>
  )
}

// ref: ed60e165564f
