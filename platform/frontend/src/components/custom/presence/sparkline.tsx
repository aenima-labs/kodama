export function Sparkline({
  points,
}: {
  points: { day: string; sessions: number }[];
}) {
  if (points.length === 0) {
    return <p className="text-muted-foreground text-xs">No sessions in the last 30 days.</p>;
  }
  const width = 160;
  const height = 36;
  const max = Math.max(...points.map((p) => p.sessions), 1);
  const step = points.length === 1 ? 0 : width / (points.length - 1);
  const d = points
    .map((p, i) => {
      const x = i * step;
      const y = height - (p.sessions / max) * (height - 2) - 1;
      return `${i === 0 ? "M" : "L"}${x.toFixed(1)},${y.toFixed(1)}`;
    })
    .join(" ");
  return (
    <svg viewBox={`0 0 ${width} ${height}`} className="text-foreground h-9 w-40" aria-hidden>
      <path d={d} fill="none" stroke="currentColor" strokeWidth="1.5" />
    </svg>
  );
}
