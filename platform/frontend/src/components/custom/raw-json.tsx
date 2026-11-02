"use client";

import type { CSSProperties } from "react";
import JsonView from "@uiw/react-json-view";

const theme = {
  "--w-rjv-font-family": "var(--font-mono)",
  "--w-rjv-background-color": "transparent",
  "--w-rjv-color": "var(--foreground)",
  "--w-rjv-key-string": "var(--foreground)",
  "--w-rjv-key-number": "var(--foreground)",
  "--w-rjv-line-color": "var(--border)",
  "--w-rjv-arrow-color": "var(--muted-foreground)",
  "--w-rjv-info-color": "var(--muted-foreground)",
  "--w-rjv-copied-color": "var(--muted-foreground)",
  "--w-rjv-copied-success-color": "var(--foreground)",
  "--w-rjv-curlybraces-color": "var(--muted-foreground)",
  "--w-rjv-colon-color": "var(--muted-foreground)",
  "--w-rjv-brackets-color": "var(--muted-foreground)",
  "--w-rjv-ellipsis-color": "var(--muted-foreground)",
  "--w-rjv-quotes-color": "var(--muted-foreground)",
  "--w-rjv-quotes-string-color": "var(--foreground)",
  "--w-rjv-type-string-color": "var(--foreground)",
  "--w-rjv-type-int-color": "var(--foreground)",
  "--w-rjv-type-float-color": "var(--foreground)",
  "--w-rjv-type-bigint-color": "var(--foreground)",
  "--w-rjv-type-boolean-color": "var(--foreground)",
  "--w-rjv-type-null-color": "var(--muted-foreground)",
  "--w-rjv-type-undefined-color": "var(--muted-foreground)",
  "--w-rjv-type-nan-color": "var(--muted-foreground)",
  "--w-rjv-type-date-color": "var(--foreground)",
  "--w-rjv-type-url-color": "var(--foreground)",
  fontSize: "11px",
  lineHeight: "1.625",
  backgroundColor: "transparent",
} as CSSProperties;

export function RawJson({ value }: { value: object }) {
  return (
    <JsonView
      value={value}
      style={theme}
      collapsed={1}
      displayDataTypes={false}
      highlightUpdates={false}
      shortenTextAfterLength={0}
    />
  );
}
