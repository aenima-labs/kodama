import { KvTable } from "./kv-table";

const cellClass = "border-b border-border/60 py-1 pr-2 pl-1 align-top font-mono wrap-break-word";

type Param = {
  name: string;
  type: string;
  notes: string;
  description: string;
  depth: number;
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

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

function requiredNames(schema: Record<string, unknown>): Set<string> {
  if (!Array.isArray(schema.required)) {
    return new Set();
  }
  return new Set(schema.required.filter((name): name is string => typeof name === "string"));
}

function typeText(prop: Record<string, unknown>): string {
  if (prop.type === "array" && isRecord(prop.items)) {
    return `${typeText(prop.items)}[]`;
  }
  if (typeof prop.type === "string") {
    return prop.type;
  }
  if (Array.isArray(prop.type)) {
    return prop.type.map((item) => (typeof item === "string" ? item : "any")).join(" | ");
  }
  if (Array.isArray(prop.enum)) {
    return "enum";
  }
  return "any";
}

function notesText(prop: Record<string, unknown>, required: boolean): string {
  const notes: string[] = [];
  if (required) {
    notes.push("required");
  }
  if (Array.isArray(prop.enum) && prop.enum.length > 0) {
    notes.push(prop.enum.map((item) => (typeof item === "string" ? item : JSON.stringify(item))).join(" | "));
  }
  if ("default" in prop) {
    const value = prop.default;
    const shown = typeof value === "string" ? value : JSON.stringify(value);
    notes.push(`default ${shown}`);
  }
  if (typeof prop.minimum === "number") {
    notes.push(`min ${prop.minimum}`);
  }
  if (typeof prop.maximum === "number") {
    notes.push(`max ${prop.maximum}`);
  }
  return notes.join(", ");
}

function pushParam(rows: Param[], name: string, prop: unknown, required: boolean, depth: number) {
  if (!isRecord(prop)) {
    rows.push({ name, type: "any", notes: required ? "required" : "", description: "", depth });
    return;
  }
  rows.push({
    name,
    type: typeText(prop),
    notes: notesText(prop, required),
    description: typeof prop.description === "string" ? prop.description : "",
    depth,
  });
  if (isRecord(prop.properties)) {
    const requiredChildren = requiredNames(prop);
    for (const [child, childProp] of Object.entries(prop.properties)) {
      pushParam(rows, child, childProp, requiredChildren.has(child), depth + 1);
    }
  }
  if (prop.type === "array" && isRecord(prop.items) && isRecord(prop.items.properties)) {
    const requiredChildren = requiredNames(prop.items);
    for (const [child, childProp] of Object.entries(prop.items.properties)) {
      pushParam(rows, child, childProp, requiredChildren.has(child), depth + 1);
    }
  }
}

function parametersOf(schema: Record<string, unknown>): Param[] {
  const properties = isRecord(schema.properties) ? schema.properties : null;
  if (properties === null) {
    return [];
  }
  const required = requiredNames(schema);
  const rows: Param[] = [];
  for (const [name, prop] of Object.entries(properties)) {
    pushParam(rows, name, prop, required.has(name), 0);
  }
  return rows;
}

export function ParameterDefinition({ value }: { value: unknown }) {
  const resolved = unwrapJson(value);
  if (resolved === null || resolved === undefined) {
    return <p className="text-muted-foreground text-xs">none</p>;
  }
  if (!isRecord(resolved) || !isRecord(resolved.properties)) {
    return <KvTable value={resolved} />;
  }
  const rows = parametersOf(resolved);
  if (rows.length === 0) {
    return <p className="text-muted-foreground text-xs">no parameters</p>;
  }
  return (
    <div className="overflow-x-auto rounded-sm border text-xs">
      <table className="w-full table-auto border-separate border-spacing-0 text-sm">
        <thead>
          <tr>
            {["name", "type", "notes"].map((column) => (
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
              <td className={cellClass} style={{ paddingLeft: 4 + row.depth * 12 }}>
                {row.name}
              </td>
              <td className={cellClass}>{row.type}</td>
              <td className={cellClass}>
                {row.notes}
                {row.description !== "" ? (
                  <div className="text-muted-foreground mt-1 whitespace-pre-wrap">{row.description}</div>
                ) : null}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
