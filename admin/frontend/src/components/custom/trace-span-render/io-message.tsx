import type { ReactNode } from "react";

import { CopyButton } from "./copy-button";

export function IoMessage({
  role,
  body,
  badge,
  isOutput,
  copyText,
  children,
}: {
  role: string;
  body?: string;
  badge?: string;
  isOutput?: boolean;
  copyText?: string;
  children?: ReactNode;
}) {
  const text = body ?? "";
  return (
    <div className="group/iosection overflow-hidden">
      <div className="flex flex-row items-center justify-between py-1 text-sm font-bold capitalize">
        <div className="flex min-w-0 items-center gap-2">
          <span>{role}</span>
          {badge ? (
            <span className="text-muted-foreground truncate font-mono text-[10px] font-medium normal-case">
              {badge}
            </span>
          ) : null}
        </div>
        <div className="mr-1 flex min-w-0 shrink opacity-0 transition-opacity group-hover/iosection:opacity-100 focus-within:opacity-100">
          <CopyButton text={copyText ?? text} />
        </div>
      </div>
      <div
        className={
          isOutput
            ? "text-muted-foreground grid grid-flow-row gap-2 bg-muted overflow-hidden rounded-md px-1 pt-1 pb-2"
            : "text-muted-foreground grid grid-flow-row gap-2 px-1 pt-1 pb-2"
        }
      >
        <div className="min-h-[1lh] space-y-2 overflow-x-auto text-sm wrap-break-word">
          {children ?? (
            <p className="mb-0 min-h-[1lh] whitespace-pre-wrap">{text === "" ? "\u00a0" : text}</p>
          )}
        </div>
      </div>
    </div>
  );
}
