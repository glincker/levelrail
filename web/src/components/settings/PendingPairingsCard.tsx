import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { LinkGlassIcon } from '@thesvg/ui-react'
import { SettingRow, SettingRows } from '@/components/ui/setting-row'
import { SettingsSection } from '../settingsKit/SettingsSection'
import { toast } from '@/components/ui/toast'
import { formatTime } from '@/lib/formatDate'
import { routeErrorMessage } from '../../lib/apiError'
import { usePairings, useRevokePairing } from '../../queries/pairings'

export function PendingPairingsCard() {
  const { t } = useTranslation(['settings', 'settingsSections'])
  const { data } = usePairings()
  const revoke = useRevokePairing()
  if (!data || data.length === 0) return null

  return (
    <SettingsSection
      id="pending-pairings"
      icon={<LinkGlassIcon size="1.4em" aria-hidden="true" />}
      title={t('pendingPairings.title')}
      description={t('pendingPairings.description')}
      summary={t('securityPage.sections.pairingsSummary', {
        ns: 'settingsSections',
        count: data.length,
      })}
      keywords={t('securityPage.sections.pairingsKeywords', {
        ns: 'settingsSections',
      })}
      modified
    >
      <SettingRows>
        {data.map((p) => (
          <SettingRow
            key={`${p.kind}:${p.id}`}
            title={<span className="font-mono text-xs">{p.id}</span>}
            badge={
              <Badge variant="muted">
                {t(`pendingPairings.kind.${p.kind}`)}
              </Badge>
            }
            description={t('pendingPairings.expires', {
              when: formatTime(new Date(p.expires_at)),
            })}
          >
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={revoke.isPending}
              onClick={() =>
                revoke.mutate(p, {
                  onSuccess: () =>
                    toast.add({
                      title: t('pendingPairings.revoked'),
                      type: 'success',
                    }),
                  onError: (err) =>
                    toast.add({
                      title: routeErrorMessage(err),
                      type: 'error',
                    }),
                })
              }
            >
              {t('pendingPairings.revoke')}
            </Button>
          </SettingRow>
        ))}
      </SettingRows>
    </SettingsSection>
  )
}

// ref: c83f1b277ac0
