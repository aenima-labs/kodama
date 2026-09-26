function cellText(value: unknown): string {
  if (value === null || value === undefined) {
    return "null";
  }
  if (typeof value === "object") {
    return JSON.stringify(value);
  }
  return String(value);
}

export function KvTable({ value }: { value: unknown }) {
  if (value === null || value === undefined) {
    return <p className="text-muted-foreground text-xs">none</p>;
  }
  if (typeof value !== "object" || Array.isArray(value)) {
    return (
      <pre className="bg-muted/40 overflow-x-auto rounded-md p-2 font-mono text-[11px] leading-relaxed whitespace-pre-wrap">
        {typeof value === "string" ? value : JSON.stringify(value, null, 2)}
      </pre>
    );
  }
  const entries = Object.entries(value);
  if (entries.length === 0) {
    return <p className="text-muted-foreground text-xs">empty</p>;
  }
  return (
    <div className="rounded-sm border text-xs">
      <table className="w-full table-auto border-separate border-spacing-0 text-sm">
        <thead className="sr-only">
          <tr>
            <th scope="col">Path</th>
            <th scope="col">Value</th>
          </tr>
        </thead>
        <tbody className="text-xs">
          {entries.map(([key, item]) => (
            <tr key={key} className="border-b">
              <td className="text-muted-foreground border-b border-border/60 py-1 pr-2 pl-1 align-top font-mono">
                {key}
              </td>
              <td className="border-b border-border/60 py-1 pr-2 pl-1 align-top font-mono wrap-break-word">
                {cellText(item)}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
