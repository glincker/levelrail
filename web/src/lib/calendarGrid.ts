export type CalendarView = 'month' | 'week'

export function startOfDay(d: Date): Date {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate())
}

export function addDays(d: Date, n: number): Date {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate() + n)
}

// Weeks start on Monday; a month view shows whole weeks around the month.
export function calendarDays(anchor: Date, view: CalendarView): Date[] {
  const monday = (d: Date) => addDays(d, -((d.getDay() + 6) % 7))
  if (view === 'week') {
    const first = monday(anchor)
    return Array.from({ length: 7 }, (_, i) => addDays(first, i))
  }
  const first = monday(new Date(anchor.getFullYear(), anchor.getMonth(), 1))
  const last = new Date(anchor.getFullYear(), anchor.getMonth() + 1, 0)
  const days: Date[] = []
  for (let d = first; d <= last || d.getDay() !== 1; d = addDays(d, 1)) {
    days.push(d)
  }
  return days
}

export function overlapsDay(start: string, end: string, day: Date): boolean {
  return new Date(start) < addDays(day, 1) && new Date(end) > day
}

export function shiftAnchor(
  anchor: Date,
  view: CalendarView,
  step: -1 | 1,
): Date {
  return view === 'week'
    ? addDays(anchor, 7 * step)
    : new Date(anchor.getFullYear(), anchor.getMonth() + step, 1)
}

// ref: c2ebc233e941
