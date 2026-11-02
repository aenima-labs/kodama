const cellClass =
  "border-b border-border/60 py-1 pr-2 pl-1 align-top font-mono wrap-break-word";

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** A string that is a JSON object or array becomes that value. Other strings stay text. */
function unwrapJson(value: unknown): unknown {
  if (typeof value !== "string") {
    return value;
  }
  const trimmed = value.trim();
  if (trimmed.length < 2) {
    return value;
  }
  const open = trimmed[0];
  const close = trimmed[trimmed.length - 1];
  if (!((open === "{" && close === "}") || (open === "[" && close === "]"))) {
    return value;
  }
  try {
    const parsed: unknown = JSON.parse(trimmed);
    if (parsed !== null && typeof parsed === "object") {
      return parsed;
    }
  } catch {
    return value;
  }
  return value;
}

function primitiveText(value: unknown): string {
  if (value === null || value === undefined) {
    return "null";
  }
  if (typeof value === "string") {
    return value;
  }
  return String(value);
}

function columnOrder(rows: Record<string, unknown>[]): string[] {
  const columns: string[] = [];
  const seen = new Set<string>();
  for (const row of rows) {
    for (const key of Object.keys(row)) {
      if (!seen.has(key)) {
        seen.add(key);
        columns.push(key);
      }
    }
  }
  return columns;
}

function StructuredValue({ value }: { value: unknown }) {
  const resolved = unwrapJson(value);
  if (Array.isArray(resolved)) {
    return <ArrayView items={resolved} />;
  }
  if (isRecord(resolved)) {
    return <KvTable value={resolved} />;
  }
  return <span className="whitespace-pre-wrap">{primitiveText(resolved)}</span>;
}

function ArrayView({ items }: { items: unknown[] }) {
  if (items.length === 0) {
    return <p className="text-muted-foreground text-xs">empty</p>;
  }
  if (items.every(isRecord)) {
    const columns = columnOrder(items);
    if (columns.length > 0) {
      return <RecordRows columns={columns} rows={items} />;
    }
  }
  return (
    <div className="flex flex-col gap-2">
      {items.map((item, index) => (
        <div key={index} className="flex min-w-0 gap-2">
          <span className="text-muted-foreground shrink-0 font-mono text-xs">{index}</span>
          <div className="min-w-0 flex-1">
            <StructuredValue value={item} />
          </div>
        </div>
      ))}
    </div>
  );
}

function RecordRows({
  columns,
  rows,
}: {
  columns: string[];
  rows: Record<string, unknown>[];
}) {
  return (
    <div className="overflow-x-auto rounded-sm border text-xs">
      <table className="w-full table-auto border-separate border-spacing-0 text-sm">
        <thead>
          <tr>
            {columns.map((column) => (
              <th
                key={column}
                scope="col"
                className="text-muted-foreground border-b border-border/60 px-1 py-1 text-left align-top font-mono text-xs font-medium"
              >
                {column}
              </th>
            ))}
          </tr>
        </thead>
        <tbody className="text-xs">
          {rows.map((row, index) => (
            <tr key={index}>
              {columns.map((column) => (
                <td key={column} className={cellClass}>
                  <StructuredValue value={row[column]} />
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function KvTable({ value }: { value: unknown }) {
  const resolved = unwrapJson(value);
  if (resolved === null || resolved === undefined) {
    return <p className="text-muted-foreground text-xs">none</p>;
  }
  if (Array.isArray(resolved)) {
    return <ArrayView items={resolved} />;
  }
  if (!isRecord(resolved)) {
    return (
      <pre className="bg-muted/40 overflow-x-auto rounded-md p-2 font-mono text-[11px] leading-relaxed whitespace-pre-wrap">
        {primitiveText(resolved)}
      </pre>
    );
  }
  const entries = Object.entries(resolved);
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
              <td className={cellClass}>
                <StructuredValue value={item} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
