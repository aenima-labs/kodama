"use client";

import { PresenceProfile } from "@/components/custom/presence-profile";
import { PresenceConfiguration } from "@/components/custom/presence-settings";
import { usePresence } from "@/components/custom/presence/frame";

export default function Page() {
  const { presenceId, detail, summary, reload } = usePresence();
  return (
    <div className="space-y-10">
      <section className="space-y-3">
        <div>
          <h2 className="text-base font-medium">Profile</h2>
          <p className="text-muted-foreground text-sm">How this presence is named and whether the family can use it.</p>
        </div>
        <PresenceProfile key={detail.presence.updated_at} presence={detail.presence} onUpdated={reload} />
      </section>

      <section className="space-y-3">
        <div>
          <h2 className="text-base font-medium">Models and prompts</h2>
          <p className="text-muted-foreground text-sm">
            Which models listen, think and speak for this presence, and which prompt versions it follows. Changes
            go into a draft; nothing reaches Kodama until you deploy it.
          </p>
        </div>
        <PresenceConfiguration presenceId={presenceId} onDeployed={reload} />
      </section>

      <p className="text-muted-foreground text-xs">
        Running backend {summary?.runtime?.backend_version || "—"} · onboarding graph{" "}
        {summary?.onboarding?.graph_version ?? "—"} · platform {summary?.build || "—"}
      </p>
    </div>
  );
}
