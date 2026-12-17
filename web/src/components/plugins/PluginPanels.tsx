import { useTranslation } from 'react-i18next'
import { LayersGlassIcon } from '@thesvg/ui-react'
import { SettingsSection } from '@/components/settingsKit/SettingsSection'
import type { Plugin } from '../../queries/plugins'

export function PluginPanels({ plugins }: Readonly<{ plugins: Plugin[] }>) {
  const { t } = useTranslation(['plugins', 'settingsSections'])
  const shown = plugins.filter(
    (p) =>
      p.state === 'enabled' && p.panels.some((panel) => panel.source == null),
  )
  if (shown.length === 0) return null
  const panels = shown.flatMap((p) =>
    p.panels
      .filter((panel) => panel.source == null)
      .map((panel) => ({ plugin: p, panel })),
  )
  return (
    <SettingsSection
      id="plugin-panels"
      icon={<LayersGlassIcon size="1.4em" aria-hidden="true" />}
      title={t('panels.title')}
      summary={t('pluginsPage.sections.panelsSummary', {
        ns: 'settingsSections',
        count: panels.length,
      })}
      keywords={panels.map(({ panel }) => panel.title).join(' ')}
    >
      <div className="grid gap-3 p-4 md:grid-cols-2">
        {panels.map(({ plugin: p, panel }) => (
          <article
            key={`${p.name}/${panel.id}`}
            className="rounded-lg border bg-card p-4 text-card-foreground"
          >
            <h3 className="font-medium">{panel.title}</h3>
            <p className="text-xs text-muted-foreground">
              {t('panels.from', { name: p.name, publisher: p.publisher })}
            </p>
            {panel.description ? (
              <p className="mt-2 text-sm">{panel.description}</p>
            ) : null}
            <dl className="mt-3 space-y-1 text-sm">
              {(panel.rows ?? []).map((row) => (
                <div key={row.label} className="flex justify-between gap-4">
                  <dt className="text-muted-foreground">{row.label}</dt>
                  <dd className="text-right break-all">{row.value}</dd>
                </div>
              ))}
            </dl>
          </article>
        ))}
      </div>
    </SettingsSection>
  )
}
