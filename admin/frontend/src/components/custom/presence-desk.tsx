"use client";

import { useEffect, useState } from "react";

import { Badge } from "@/components/ui/badge";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api, type Invite, type Presence, type PresenceDetail } from "@/lib/api";
import { PresenceAccess } from "@/components/custom/presence-access";
import { PresenceOverview } from "@/components/custom/presence-overview";
import { PresenceSettingsPanel } from "@/components/custom/presence-settings";

export function PresenceDesk({ presenceId }: { presenceId: string }) {
  const [detail, setDetail] = useState<PresenceDetail | null>(null);
  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    api
      .presence(presenceId)
      .then(setDetail)
      .catch((err: unknown) => setError(err instanceof Error ? err : new Error(String(err))));
  }, [presenceId]);

  if (error) {
    throw error;
  }

  if (detail === null) {
    return <p className="text-muted-foreground text-sm">Loading presence…</p>;
  }

  function onUpdated(p: Presence) {
    setDetail((curr) => (curr === null ? curr : { ...curr, presence: p }));
  }

  function onMinted(invite: Invite) {
    setDetail((curr) =>
      curr === null ? curr : { ...curr, invites: [invite, ...curr.invites] },
    );
  }

  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-lg font-semibold">{detail.presence.display_name}</h1>
        <p className="text-muted-foreground font-mono text-sm">{detail.presence.slug}</p>
      </div>
      <Tabs defaultValue="overview">
        <TabsList>
          <TabsTrigger value="overview">Overview</TabsTrigger>
          <TabsTrigger value="access">Access</TabsTrigger>
          <TabsTrigger value="settings">Settings</TabsTrigger>
        </TabsList>
        <TabsContent value="overview">
          <PresenceOverview
            key={detail.presence.updated_at}
            presence={detail.presence}
            onUpdated={onUpdated}
          />
        </TabsContent>
        <TabsContent value="access">
          <PresenceAccess
            presenceId={presenceId}
            invites={detail.invites}
            onMinted={onMinted}
          />
        </TabsContent>
        <TabsContent value="settings">
          <PresenceSettingsPanel presenceId={presenceId} />
        </TabsContent>
      </Tabs>
      <Badge variant="outline">{detail.presence.status}</Badge>
    </div>
  );
}
