import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { BrandTile } from './BrandLogoBadge'

const BRANDS = [
  { id: 'synology', label: 'Synology' },
  { id: 'truenas', label: 'TrueNAS' },
  { id: 'unraid', label: 'Unraid' },
  { id: 'qnap', label: 'QNAP' },
  { id: 'other', label: '' },
] as const

type Brand = (typeof BRANDS)[number]['id']

const STEPS = ['one', 'two', 'three'] as const

// What to switch on at the NAS before the form below can work.
export function NasGuide({ sftp }: Readonly<{ sftp: boolean }>) {
  const { t } = useTranslation('backups')
  const [brand, setBrand] = useState<Brand>('synology')
  return (
    <section className="space-y-2 rounded-md border p-3 text-sm">
      <h3 className="font-medium">{t('nasTarget.title')}</h3>
      <div className="flex flex-wrap gap-1.5">
        {BRANDS.map((b) => (
          <Button
            key={b.id}
            type="button"
            size="sm"
            variant={b.id === brand ? 'secondary' : 'outline'}
            aria-pressed={b.id === brand}
            onClick={() => {
              setBrand(b.id)
            }}
          >
            {b.label ? (
              <BrandTile name={b.id} label={b.label} size="xs" />
            ) : null}
            {b.label || t('nasTarget.otherBrand')}
          </Button>
        ))}
      </div>
      <ol className="list-decimal space-y-1 pl-5 text-muted-foreground">
        {STEPS.map((step) => (
          <li key={step}>{t(`nasTarget.steps.${brand}.${step}`)}</li>
        ))}
      </ol>
      {sftp ? null : (
        <p className="text-muted-foreground">{t('nasTarget.sftpHint')}</p>
      )}
    </section>
  )
}

// ref: 5e021ea98f4a
