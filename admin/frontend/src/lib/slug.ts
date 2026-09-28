export function donorSlug(displayName: string): string {
  const rest = displayName
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
  if (rest === "") {
    throw new Error("display name must contain a letter or digit for the slug");
  }
  return `donor-${rest}`;
}

export function isRunDone(status: string): boolean {
  return status === "passed" || status === "failed" || status === "error" || status === "canceled";
}

export function isRunComparable(status: string): boolean {
  return status === "passed" || status === "failed";
}
