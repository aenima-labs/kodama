"use client";

import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { InviteStateBadge, LinkPanel, inviteFor, inviteState } from "@/components/custom/presence/access";
import { formatWhen } from "@/components/custom/presence/format";
import { api, type Invite, type Listener } from "@/lib/api";

/**
 * Listener links that name nobody. Whoever enrolls through one is an
 * anonymous listener: no name, no relationship, nothing remembered between
 * sessions. Kept for quick try-outs; family members get a named listener.
 */
export function AnonymousLinks({
  presenceId,
  invites,
  busy,
  run,
}: {
  presenceId: string;
  invites: Invite[];
  busy: boolean;
  run: (action: () => Promise<unknown>) => Promise<boolean>;
}) {
  const open = invites.filter((inv) => inv.role === "listener" && !inv.listener_id && inviteState(inv) === "open");

  return (
    <div className="space-y-3">
      <p className="text-muted-foreground max-w-2xl text-sm">
        For a quick try-out only. Whoever opens one of these becomes an anonymous listener: Kodama does not know
        who they are and keeps nothing between their sessions. For a family member, add a named listener above.
      </p>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={busy}
        onClick={() => run(() => api.mintInvite(presenceId, "listener"))}
      >
        Create anonymous listener link
      </Button>
      {open.length > 0 ? (
        <div className="grid gap-3 xl:grid-cols-2">
          {open.map((inv) => (
            <LinkPanel
              key={inv.id}
              invite={inv}
              busy={busy}
              onCancel={() => run(() => api.revokeInvite(inv.id))}
              onEmail={(to, note) => run(() => api.emailInvite(inv.id, { to, ...(note ? { note } : {}) }))}
            />
          ))}
        </div>
      ) : null}
    </div>
  );
}

/** Every invite ever minted on the presence, newest first, with who it was for. */
export function LinkHistory({
  invites,
  donorName,
  listeners,
}: {
  invites: Invite[];
  donorName: string;
  listeners: Listener[];
}) {
  if (invites.length === 0) {
    return <p className="text-muted-foreground text-sm">No links created yet.</p>;
  }
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>For</TableHead>
          <TableHead>Code</TableHead>
          <TableHead>State</TableHead>
          <TableHead>Created</TableHead>
          <TableHead>By</TableHead>
          <TableHead>Used</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {invites.map((inv) => (
          <TableRow key={inv.id}>
            <TableCell>{inviteFor(inv, donorName, listeners)}</TableCell>
            <TableCell className="font-mono text-xs">{inv.code}</TableCell>
            <TableCell>
              <InviteStateBadge state={inviteState(inv)} />
            </TableCell>
            <TableCell className="text-muted-foreground">{formatWhen(inv.created_at)}</TableCell>
            <TableCell className="text-muted-foreground">{inv.created_by || "—"}</TableCell>
            <TableCell className="text-muted-foreground">{formatWhen(inv.consumed_at)}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}
