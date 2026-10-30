export function spanErrorStack(error: unknown): string {
  if (typeof error !== "object" || error === null) {
    return "";
  }
  const stack = (error as { stack?: unknown }).stack;
  return typeof stack === "string" ? stack : "";
}

export function runErrorHeadline(error: string): string {
  const line = error.split("\n", 1)[0] ?? "";
  return line.trim();
}

export function runErrorTrace(error: string, errorStack: string): string {
  const stack = errorStack.trim();
  if (stack !== "") {
    return stack;
  }
  return error.split("\n").slice(1).join("\n").trim();
}
