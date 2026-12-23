// DEV only: the schedule overview and custom dashboard reads.
import type { ScheduleEntry, ScheduleOverview } from '../../queries/schedules'
import type {
  CustomDashboard,
  DashboardDoc,
  DashboardTemplate,
  DashboardWidget,
  WidgetSize,
  WidgetType,
} from '../../types/dashboards'
import type { ScenarioData } from './scenarios'
import { ago, ahead, days, hours } from './factories'

const SCHEDULE_DAYS = 7

export function scheduleOverview(data: ScenarioData): ScheduleOverview {
  const items: ScheduleEntry[] = []
  const add = (
    kind: ScheduleEntry['kind'],
    resource_type: string,
    target: string | undefined,
    label: string,
    firstHour: number,
    everyHours: number,
  ) => {
    if (!target) return
    for (let h = firstHour; h < SCHEDULE_DAYS * 24; h += everyHours) {
      items.push({
        kind,
        resource_type,
        targets: [target],
        label,
        at: ahead(hours(h)),
      })
    }
  }
  const app = data.apps[0]?.name
  add('backup', 'database', data.databases[0]?.name, 'Nightly backup', 5, 24)
  add('task', 'app', app, 'Send digest emails', 9, 48)
  add('restart', 'app', data.apps[1]?.name ?? app, 'Weekly restart', 30, 168)
  add('deploy', 'app', app, 'Release window', 52, 168)
  items.sort((a, b) => a.at.localeCompare(b.at))
  return {
    from: ago(0),
    to: ahead(days(SCHEDULE_DAYS)),
    days: SCHEDULE_DAYS,
    items,
    truncated: false,
  }
}

function widget(
  id: string,
  type: WidgetType,
  size: WidgetSize,
): DashboardWidget {
  return { id, type, size }
}

function doc(name: string, widgets: DashboardWidget[]): DashboardDoc {
  return { version: 1, name, time_range: '24h', widgets }
}

const OPERATIONS = doc('Operations', [
  widget('counts', 'resource_counts', 'M'),
  widget('alerts', 'alert_status', 'S'),
  widget('deploys', 'deploy_timeline', 'M'),
  widget('capacity', 'node_capacity', 'M'),
])

const RELEASES = doc('Releases', [
  widget('activity', 'deploy_activity', 'L'),
  widget('attention', 'attention', 'M'),
])

export const DASHBOARD_TEMPLATES: DashboardTemplate[] = [
  { key: 'operations', doc: OPERATIONS },
  { key: 'releases', doc: RELEASES },
]

export function dashboardList(data: ScenarioData): CustomDashboard[] {
  if (data.apps.length === 0) return []
  return [OPERATIONS, RELEASES].map((d, i) => ({
    id: `db-${i + 1}`,
    owner: 'dana',
    scope: i === 0 ? 'shared' : 'user',
    is_default: i === 0,
    name: d.name,
    editable: true,
    created_at: ago(days(12)),
    updated_at: ago(hours(6)),
    doc: d,
  }))
}

// ref: 7c7bdec0532a
