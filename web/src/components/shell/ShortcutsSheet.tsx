import { useTranslation } from 'react-i18next'
import { DialogTitle } from '@/components/ui/dialog'
import { ModalHeader, ModalShell } from '@/components/ui/modal-shell'
import { Kbd } from '@/components/kit'
import { useExperimentalFeatures } from '@/hooks/useExperimental'
import { isFeatureLocked } from '@/lib/experimental'
import { useRouteAvailable } from '@/lib/routeAvailability'
import { DEPLOYMENT_SHORTCUTS } from '@/lib/deploymentsKeyboard'
import { OVERVIEW_SHORTCUTS } from '@/components/overview/useOverviewHotkeys'
import { CANVAS_SHORTCUTS, GO_TARGETS, OPEN_CLI_KEY } from '@/lib/shortcuts'

interface Row {
  keys: string[]
  label: string
}

function Group({ title, rows }: { title: string; rows: Row[] }) {
  if (rows.length === 0) return null
  return (
    <section aria-label={title} className="flex flex-col gap-1.5">
      <h3 className="text-xs font-medium text-muted-foreground">{title}</h3>
      <ul className="grid grid-cols-1 gap-x-6 gap-y-1.5 sm:grid-cols-2">
        {rows.map((r) => (
          <li
            key={`${r.keys.join('-')}-${r.label}`}
            className="flex items-center justify-between gap-3 text-sm"
          >
            <span>{r.label}</span>
            <Kbd keys={r.keys} />
          </li>
        ))}
      </ul>
    </section>
  )
}

export interface ShortcutsSheetProps {
  open: boolean
  onOpenChange: (open: boolean) => void
}

/** One reference for every chord, shared by the global ? key and the deployments page. */
export function ShortcutsSheet({ open, onOpenChange }: ShortcutsSheetProps) {
  const { t } = useTranslation('palette')
  const enabled = useExperimentalFeatures()
  const routeAvailable = useRouteAvailable()

  const goRows: Row[] = Object.entries(GO_TARGETS)
    .filter(
      ([, g]) =>
        (!g.requiresRoute || routeAvailable(g.to)) &&
        !isFeatureLocked(g.feature, enabled),
    )
    .map(([key, g]) => ({ keys: ['g', key], label: g.label }))
  goRows.push({
    keys: ['g', OPEN_CLI_KEY],
    label: t('shortcutsSheet.openCli'),
  })

  const globalRows: Row[] = [
    { keys: ['Ctrl/Cmd', 'K'], label: t('shortcutsSheet.palette') },
    { keys: ['Hold', 'L'], label: t('shortcutsSheet.quickNav') },
    { keys: ['/'], label: t('shortcutsSheet.search') },
    { keys: ['Esc'], label: t('shortcutsSheet.close') },
    { keys: ['?'], label: t('shortcutsSheet.show') },
    { keys: ['v'], label: t('shortcutsSheet.viewMode') },
    { keys: ['Ctrl/Cmd', 'B'], label: t('shortcutsSheet.sidebar') },
    { keys: ['p'], label: t('shortcutsSheet.pin') },
  ]
  const listRows: Row[] = [
    { keys: ['j', 'k'], label: t('shortcutsSheet.moveRows') },
    { keys: ['x'], label: t('shortcutsSheet.selectRow') },
    { keys: ['Enter'], label: t('shortcutsSheet.openRow') },
  ]
  const inboxRows: Row[] = [
    { keys: ['j', 'k'], label: t('shortcutsSheet.moveRows') },
    { keys: ['e'], label: t('shortcutsSheet.archive') },
    { keys: ['#'], label: t('shortcutsSheet.delete') },
    { keys: ['z'], label: t('shortcutsSheet.undo') },
  ]
  const appRows: Row[] = OVERVIEW_SHORTCUTS.map((s) => ({
    keys: [...s.keys],
    label: t(`shortcutsSheet.${s.labelKey}`),
  }))
  const canvasRows: Row[] = CANVAS_SHORTCUTS.map((s) => ({
    keys: s.keys.map((k) =>
      k === 'Arrows' ? t('shortcutsSheet.keyArrows') : k,
    ),
    label: t(`shortcutsSheet.${s.labelKey}`),
  }))
  const deployRows: Row[] = DEPLOYMENT_SHORTCUTS.map((s) => ({
    keys: s.keys,
    label: s.label,
  }))

  return (
    <ModalShell open={open} onOpenChange={onOpenChange} size="md" focusBody>
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('keyboardShortcuts')}</DialogTitle>
        </ModalHeader>
        <div className="flex flex-col gap-4">
          <Group title={t('shortcutsSheet.groups.global')} rows={globalRows} />
          <Group title={t('shortcutsSheet.groups.goTo')} rows={goRows} />
          <Group title={t('shortcutsSheet.groups.lists')} rows={listRows} />
          <Group title={t('shortcutsSheet.groups.inbox')} rows={inboxRows} />
          <Group title={t('shortcutsSheet.groups.app')} rows={appRows} />
          <Group title={t('shortcutsSheet.groups.canvas')} rows={canvasRows} />
          <Group
            title={t('shortcutsSheet.groups.deployments')}
            rows={deployRows}
          />
        </div>
      </div>
    </ModalShell>
  )
}

// ref: bb3a1451a4d1
