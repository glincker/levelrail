import { lazy, Suspense, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { DetachHost } from '../../domainAttach/DomainAttachActions'
import type { DomainDetail } from '../../../types/domainDetail'
import { DetailCard, Row } from '../parts'

const Attach = lazy(() =>
  import('../../domainAttach/AttachDialog').then((m) => ({
    default: m.AttachDialog,
  })),
)

export default function SettingsTab({ d }: Readonly<{ d: DomainDetail }>) {
  const { t } = useTranslation('domainDetail')
  const [dialog, setDialog] = useState<'attach' | 'detach' | null>(null)
  return (
    <DetailCard id="settings" title={t('settings.title')}>
      <dl className="dd-dl">
        <Row label={t('routing.app')}>
          {d.app ? (
            <Link to="/apps/$name" params={{ name: d.app.name }}>
              {d.app.name}
            </Link>
          ) : (
            t('routing.none')
          )}
        </Row>
      </dl>
      <p className="dd-muted">
        {d.app ? t('settings.detachBody') : t('settings.attachBody')}
      </p>
      <div>
        {d.app ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => setDialog('detach')}
          >
            {t('actions.detach')}
          </Button>
        ) : (
          <Button type="button" size="sm" onClick={() => setDialog('attach')}>
            {t('actions.attach')}
          </Button>
        )}
      </div>
      {dialog === 'attach' ? (
        <Suspense fallback={null}>
          <Attach hostname={d.hostname} onClose={() => setDialog(null)} />
        </Suspense>
      ) : null}
      {dialog === 'detach' && d.app ? (
        <DetachHost
          appId={d.app.id}
          hostname={d.hostname}
          onClose={() => setDialog(null)}
        />
      ) : null}
    </DetailCard>
  )
}

// ref: a47ee82a0b6c
