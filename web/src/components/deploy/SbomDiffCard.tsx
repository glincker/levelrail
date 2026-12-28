import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useSbomDiff } from '../../queries/sbomDiff'

function List({ title, lines }: { title: string; lines: string[] }) {
  if (lines.length === 0) return null
  return (
    <div className="flex flex-col gap-1">
      <h4 className="text-xs font-medium">
        {title} ({lines.length})
      </h4>
      <ul className="max-h-40 overflow-auto font-mono text-xs">
        {lines.map((l, i) => (
          <li key={`${i}-${l}`} className="break-words">
            {l}
          </li>
        ))}
      </ul>
    </div>
  )
}

// What a promotion or approval would bring in: packages and licenses.
export default function SbomDiffCard({
  appName,
  against,
  image = '',
}: {
  appName: string
  against: string
  image?: string
}) {
  const { t } = useTranslation('deploys')
  const [open, setOpen] = useState(false)
  const diff = useSbomDiff(appName, against, image, open)
  const d = diff.data
  return (
    <div className="flex flex-col gap-2 text-sm">
      <Button
        type="button"
        size="sm"
        variant="outline"
        className="self-start"
        aria-expanded={open}
        onClick={() => {
          setOpen(!open)
        }}
      >
        {t('sbomDiff.action')}
      </Button>
      {open ? (
        <div className="flex flex-col gap-2 rounded-lg border p-3">
          {diff.isPending ? <p role="status">{t('sbomDiff.loading')}</p> : null}
          {diff.isError ? (
            <p role="alert" className="text-tone-warning">
              {diff.error.message}
            </p>
          ) : null}
          {d && d.state !== 'ok' ? <p>{d.note}</p> : null}
          {d?.state === 'ok' ? (
            <>
              {d.added.length + d.removed.length + d.changed.length === 0 ? (
                <p>{t('sbomDiff.same')}</p>
              ) : null}
              {d.new_licenses.length > 0 ? (
                <p className="text-tone-warning">
                  {t('sbomDiff.newLicenses', {
                    licenses: d.new_licenses.join(', '),
                  })}
                </p>
              ) : null}
              <List
                title={t('sbomDiff.added')}
                lines={d.added.map((p) =>
                  [p.name, p.version, p.license].filter(Boolean).join(' '),
                )}
              />
              <List
                title={t('sbomDiff.changed')}
                lines={d.changed.map((p) => `${p.name} ${p.from} -> ${p.to}`)}
              />
              <List
                title={t('sbomDiff.removed')}
                lines={d.removed.map((p) =>
                  [p.name, p.version].filter(Boolean).join(' '),
                )}
              />
              {d.truncated ? <p>{t('sbomDiff.truncated')}</p> : null}
            </>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}

// ref: ff22b7cbbd43
