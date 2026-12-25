import {
  AlarmClockGlassIcon,
  ArchiveGlassIcon,
  DatabaseGlassIcon,
  RocketGlassIcon,
  RotateCwGlassIcon,
  TerminalGlassIcon,
  WorkflowGlassIcon,
  WrenchGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import type { ScheduleKind } from '@/queries/schedules'

export const KIND_ICON: Record<ScheduleKind, UiIcon> = {
  backup: ArchiveGlassIcon,
  task: TerminalGlassIcon,
  restart: RotateCwGlassIcon,
  deploy: RocketGlassIcon,
  sleep: AlarmClockGlassIcon,
  wake: AlarmClockGlassIcon,
  maintenance: WrenchGlassIcon,
  pipeline: WorkflowGlassIcon,
  sql: DatabaseGlassIcon,
}

// ref: 17bae16c1adf
