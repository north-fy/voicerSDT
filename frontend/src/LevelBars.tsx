const levelWeights = [0.45, 0.85, 1, 0.62]

export function LevelBars({level, live}: { level: number; live: boolean }) {
  return (
    <span className={`level ${live ? 'is-live' : ''}`} aria-hidden="true">
      {levelWeights.map((weight, index) => (
        <i
          key={index}
          style={live ? {height: `${3 + Math.round(level * 15 * weight)}px`} : undefined}
        />
      ))}
    </span>
  )
}
