"use client";

import { QRCodeSVG } from "qrcode.react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { api, type Invite } from "@/lib/api";

export function PresenceAccess({
  presenceId,
  invites,
  onMinted,
}: {
  presenceId: string;
  invites: Invite[];
  onMinted: (invite: Invite) => void;
}) {
  async function mint(role: "donor" | "listener") {
    const invite = await api.mintInvite(presenceId, role);
    onMinted(invite);
  }

  return (
    <div className="space-y-4">
      <div className="flex gap-2">
        <Button type="button" onClick={() => mint("donor")}>
          Mint donor invite
        </Button>
        <Button type="button" variant="secondary" onClick={() => mint("listener")}>
          Mint listener invite
        </Button>
      </div>
      {invites.length === 0 ? (
        <p className="text-muted-foreground text-sm">No invites yet.</p>
      ) : (
        <ul className="grid gap-4 sm:grid-cols-2">
          {invites.map((inv) => (
            <li key={inv.id} className="space-y-2 rounded-lg border p-4">
              <div className="flex items-center justify-between gap-2">
                <span className="font-mono text-lg">{inv.code}</span>
                <Badge variant="outline">{inv.role}</Badge>
              </div>
              <Badge variant={inv.status === "pending" ? "secondary" : "outline"}>{inv.status}</Badge>
              {inv.status === "pending" ? (
                <div className="bg-background flex justify-center p-2">
                  <QRCodeSVG value={inv.code} size={128} />
                </div>
              ) : null}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
