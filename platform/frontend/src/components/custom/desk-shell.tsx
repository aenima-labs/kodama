import type { ReactNode } from "react";

import { AuthCard } from "@/components/custom/auth-gate";
import { DeskFrame } from "@/components/custom/desk-frame";
import type { Session } from "@/lib/session";

export function DeskShell({
  session,
  children,
}: {
  session: Session;
  children: ReactNode;
}) {
  if (session.kind !== "in") {
    return <AuthCard status={session.status} message={session.message} />;
  }
  return <DeskFrame operator={session.operator}>{children}</DeskFrame>;
}
