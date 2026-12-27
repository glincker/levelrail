import { type NasHealthSample } from '../../queries/nas'
import { timeX, timeY, type TimeBox } from '../kit/sparkPath'

type Metric = 'max_disk_temp_c' | 'max_volume_used_percent'

// A missing or failed reading ends the line, so a gap is never drawn as zero.
export function seriesPath(
  samples: NasHealthSample[],
  metric: Metric,
  box: TimeBox,
): string {
  let path = ''
  let open = false
  for (const s of samples) {
    const v = s[metric]
    if (!s.reachable || !v) {
      open = false
      continue
    }
    const point = `${timeX(Date.parse(s.checked_at), box)} ${timeY(v, box)}`
    path += open ? `L${point} ` : `M${point} h0.01 `
    open = true
  }
  return path.trim()
}

// ref: 279ad69b99bd
