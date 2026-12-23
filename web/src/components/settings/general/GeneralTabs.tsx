import { useState, type ReactNode } from 'react'
import { useLocation } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import {
  GENERAL_TABS,
  TAB_HASH_PREFIX,
  tabForHash,
  type GeneralTab,
} from './tabAnchors'

/** Sub tabs for General settings; panels stay mounted so drafts and anchors survive. */
export function GeneralTabs({
  panels,
  marks,
}: {
  panels: Record<GeneralTab, ReactNode>
  marks: Partial<Record<GeneralTab, 'attention' | 'unsaved'>>
}) {
  const { t } = useTranslation('settingsSections')
  const hash = useLocation({ select: (l) => l.hash })
  const [state, setState] = useState(() => ({
    hash,
    tab: tabForHash(hash) ?? 'overview',
  }))
  if (state.hash !== hash) {
    setState({ hash, tab: tabForHash(hash) ?? state.tab })
  }

  function select(value: unknown) {
    const tab = GENERAL_TABS.find((id) => id === value)
    if (!tab) return
    setState({ hash, tab })
    // replaceState keeps a shareable link without tripping the unsaved guard.
    window.history.replaceState(
      window.history.state,
      '',
      `#${TAB_HASH_PREFIX}${tab}`,
    )
  }

  return (
    <Tabs value={state.tab} onValueChange={select} className="gap-3">
      <TabsList aria-label={t('general.tabs.label')}>
        {GENERAL_TABS.map((tab) => (
          <TabsTrigger key={tab} value={tab}>
            {t(`general.tabs.${tab}`)}
            {marks[tab] ? (
              <>
                <span
                  aria-hidden="true"
                  className="size-1.5 rounded-full bg-warning"
                />
                <span className="sr-only">
                  {t(`general.tabs.${marks[tab]}`)}
                </span>
              </>
            ) : null}
          </TabsTrigger>
        ))}
      </TabsList>
      {GENERAL_TABS.map((tab) => (
        <TabsContent key={tab} value={tab} keepMounted className="space-y-3">
          {panels[tab]}
        </TabsContent>
      ))}
    </Tabs>
  )
}
