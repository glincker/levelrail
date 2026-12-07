import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { CodeBlock, CommandBlock } from '@/components/ui/code-block'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useBrand } from '../../hooks/useBrand'
import type { SettingId } from '../../lib/appSettingsIndex'
import { clientName } from '../../lib/cliCommand'
import {
  settingCommandLines,
  type ResolvedCommands,
  type SettingValues,
} from '../../lib/settingCommands'

// The file name used by the apply command, not UI copy.
const SPEC_FILE = 'app.yaml'

/** An app setting from the shared index, or a page that brings its own commands. */
export type CommandSource =
  | { settingId: SettingId; app: string; commands?: never }
  | { settingId: string; app?: never; commands: ResolvedCommands | null }

export type CommandTabsProps = CommandSource & {
  /** Translated setting title, used in the agent prompt. */
  title: string
  values?: SettingValues
  /** The dashboard form; stays mounted so typed input survives a tab switch. */
  children: ReactNode
}

export function CommandTabs(props: CommandTabsProps) {
  const { title, values, children, app } = props
  const { t } = useTranslation('settingsKit')
  const brand = useBrand()
  const commands =
    props.commands === undefined
      ? settingCommandLines(
          props.settingId,
          props.app,
          clientName(brand),
          values,
        )
      : props.commands
  return (
    <Tabs defaultValue="dashboard">
      <TabsList aria-label={t('tabs.label')}>
        <TabsTrigger value="dashboard">{t('tabs.dashboard')}</TabsTrigger>
        <TabsTrigger value="cli">{t('tabs.cli')}</TabsTrigger>
        <TabsTrigger value="agent">{t('tabs.agent')}</TabsTrigger>
      </TabsList>
      <TabsContent value="dashboard" keepMounted>
        {children}
      </TabsContent>
      <TabsContent value="cli" className="space-y-3">
        {commands ? (
          <CliLines commands={commands} />
        ) : (
          <p className="text-muted-foreground">{t('cli.missing')}</p>
        )}
      </TabsContent>
      <TabsContent value="agent" className="space-y-3">
        {commands ? (
          <CodeBlock
            code={agentPrompt()}
            label={t('agent.label')}
            wrap
            wrapToggle={false}
          />
        ) : (
          <p className="text-muted-foreground">{t('cli.missing')}</p>
        )}
      </TabsContent>
    </Tabs>
  )

  function agentPrompt(): string {
    if (!commands) return ''
    const base = { product: brand.Name, app, setting: title }
    const view = commands.view.join('; ')
    if (commands.change.length === 0) {
      return t(app ? 'agent.read' : 'agent.readPage', { ...base, view })
    }
    const prompt = t(app ? 'agent.change' : 'agent.changePage', {
      ...base,
      change: commands.change[0],
      view,
    })
    return commands.yaml ? `${prompt}\n\n${commands.yaml}` : prompt
  }
}

function CliLines({ commands }: { commands: ResolvedCommands }) {
  const { t } = useTranslation('settingsKit')
  return (
    <>
      {commands.yaml ? (
        <CodeBlock code={commands.yaml} language="yaml" title={SPEC_FILE} />
      ) : null}
      {commands.change.length > 0 ? (
        <Group title={t('cli.change')} lines={commands.change} />
      ) : null}
      <Group title={t('cli.view')} lines={commands.view} />
    </>
  )
}

function Group({ title, lines }: { title: string; lines: string[] }) {
  return (
    <div className="space-y-1.5">
      <h3 className="text-xs font-medium text-foreground">{title}</h3>
      {lines.map((line) => (
        <CommandBlock key={line} code={line} label={title} wrap />
      ))}
    </div>
  )
}

// ref: 3f8502c1bd46
