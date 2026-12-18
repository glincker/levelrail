import { Link } from '@tanstack/react-router'
import { LayoutGridGlassIcon } from '@thesvg/ui-react'
import { SidebarMenuButton } from '@/components/ui/sidebar'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { useShellMode } from '../../hooks/useViewMode'
import { BETA_FEATURES_PATH, lockedSearch } from '../../lib/experimental'

// Always-visible Classic/Canvas switch; without the beta flag it leads to the toggle.
export function ShellModeToggle() {
  const t = useUntypedNamespaceT('canvas')
  const shell = useShellMode()
  const icon = <LayoutGridGlassIcon size="1.4em" />
  if (!shell.available) {
    return (
      <SidebarMenuButton
        render={
          <Link to={BETA_FEATURES_PATH} search={lockedSearch('canvas')} />
        }
        tooltip={t('shell.switchToCanvas')}
      >
        {icon}
        <span>{t('shell.switchToCanvas')}</span>
      </SidebarMenuButton>
    )
  }
  return (
    <SidebarMenuButton
      onClick={() => {
        shell.setMode(shell.mode === 'canvas' ? 'classic' : 'canvas')
      }}
      tooltip={
        shell.mode === 'canvas'
          ? t('shell.switchToClassic')
          : t('shell.switchToCanvas')
      }
    >
      {icon}
      <span>
        {shell.mode === 'canvas'
          ? t('shell.switchToClassic')
          : t('shell.switchToCanvas')}
      </span>
    </SidebarMenuButton>
  )
}

// ref: 756c6c8eb728
