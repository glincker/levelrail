import { generatedAvatarSpec, type AvatarStyle } from '../lib/generatedAvatar'

// Flat vector art only: no gradients, no blur.
export function GeneratedAvatar({
  id,
  name,
  style,
}: {
  id: string
  name: string
  style: AvatarStyle
}) {
  const s = generatedAvatarSpec(id, name)
  const text = (
    <text
      x="50"
      y="50"
      textAnchor="middle"
      dominantBaseline="central"
      fontSize="38"
      fontWeight="600"
      fill={s.ink}
    >
      {s.initials}
    </text>
  )
  return (
    <svg
      viewBox="0 0 100 100"
      aria-hidden="true"
      // Menu buttons size every nested svg as an icon, so this one has to insist.
      className="absolute inset-0 !size-full"
    >
      <rect width="100" height="100" fill={s.base} />
      {style === 'duotone' ? (
        <>
          <rect x="50" width="50" height="100" fill={s.accent} opacity="0.55" />
          {text}
        </>
      ) : null}
      {style === 'identicon'
        ? s.cells.map((on, i) =>
            on ? (
              <rect
                key={i}
                x={10 + (i % 5) * 16}
                y={10 + Math.floor(i / 5) * 16}
                width="16"
                height="16"
                fill={s.ink}
              />
            ) : null,
          )
        : null}
      {style === 'rings' ? (
        <>
          {[44, 32, 20, 8].map((r, i) => (
            <circle
              key={r}
              cx="50"
              cy="50"
              r={r}
              fill={i % 2 === 0 ? s.accent : s.base}
            />
          ))}
        </>
      ) : null}
      {style === 'stripes' ? (
        <>
          {[0, 1, 2, 3, 4].map((i) => (
            <rect
              key={i}
              y={i * 20}
              width="100"
              height="10"
              fill={s.accent}
              opacity="0.6"
            />
          ))}
          {text}
        </>
      ) : null}
      {style === 'dots' ? (
        <>
          {[15, 35, 55, 75, 95].flatMap((x) =>
            [15, 35, 55, 75, 95].map((y) => (
              <circle
                key={`${x}-${y}`}
                cx={x}
                cy={y}
                r="4"
                fill={s.accent}
                opacity="0.6"
              />
            )),
          )}
          {text}
        </>
      ) : null}
      {style === 'solid' ? text : null}
    </svg>
  )
}
