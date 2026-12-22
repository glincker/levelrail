import {
  AlertRuleGlassIcon,
  BackupGlassIcon,
  BatteryGlassIcon,
  BroomGlassIcon,
  CertificateGlassIcon,
  CronJobGlassIcon,
  DatabaseGlassIcon,
  DeployGlassIcon,
  MailGlassIcon,
  MemoryStickGlassIcon,
  NetworkGlassIcon,
  SearchGlassIcon,
  ServerGlassIcon,
  UptimeCheckGlassIcon,
  CylinderGlassIcon,
} from '@thesvg/ui-react'

// First match wins, so specific kinds sit above their family prefix.
const ICONS: [RegExp, typeof AlertRuleGlassIcon][] = [
  [/^database_backup|^backup/, BackupGlassIcon],
  [/^database/, DatabaseGlassIcon],
  [/^deploy/, DeployGlassIcon],
  [/^job/, CronJobGlassIcon],
  [/^monitor/, UptimeCheckGlassIcon],
  [/^node/, ServerGlassIcon],
  [/^mesh/, NetworkGlassIcon],
  [/^volume/, CylinderGlassIcon],
  [/^email/, MailGlassIcon],
  [/^cleanup/, BroomGlassIcon],
  [/^ups/, BatteryGlassIcon],
  [/^oom/, MemoryStickGlassIcon],
  [/^cert/, CertificateGlassIcon],
  [/^query/, SearchGlassIcon],
]

export function AlertKindIcon({ kind }: { kind: string }) {
  const Icon = ICONS.find(([re]) => re.test(kind))?.[1] ?? AlertRuleGlassIcon
  return (
    <Icon
      className="size-5 shrink-0 text-muted-foreground"
      aria-hidden="true"
      data-testid="alert-kind-icon"
    />
  )
}

// ref: f0addb063c13
