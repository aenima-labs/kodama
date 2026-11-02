"use client";

import { useState } from "react";

import { AnonymousLinks, LinkHistory } from "@/components/custom/presence-access";
import { PresenceDevices, PresencePads } from "@/components/custom/presence-devices";
import { PresencePeople } from "@/components/custom/presence-people";
import { useAccess, useAction } from "@/components/custom/presence/access";
import { usePresence } from "@/components/custom/presence/frame";

function Section({
  title,
  description,
  children,
}: {
  title: string;
  description?: string;
  children: React.ReactNode;
}) {
  return (
    <section className="space-y-3">
      <div>
        <h2 className="text-base font-medium">{title}</h2>
        {description ? <p className="text-muted-foreground text-sm">{description}</p> : null}
      </div>
      {children}
    </section>
  );
}

export default function Page() {
  const { presenceId, detail, reload } = usePresence();
  const [tick, setTick] = useState(0);
  const { listeners, passkeys, devices, error: loadError } = useAccess(presenceId, tick);
  const { run, busy, error } = useAction(() => {
    setTick((n) => n + 1);
    reload();
  });
  const donorName = detail.presence.display_name;
  const shared = { busy, run };

  return (
    <div className="space-y-10">
      {error || loadError ? <p className="text-destructive text-sm">{error ?? loadError}</p> : null}

      <Section
        title="People"
        description="Who can open this presence. Each person signs in with their own passkey, created from a one-use enrollment link."
      >
        <PresencePeople
          presenceId={presenceId}
          donorName={donorName}
          invites={detail.invites}
          listeners={listeners}
          passkeys={passkeys}
          devices={devices}
          {...shared}
        />
      </Section>

      <Section title="Signed-in devices">
        <PresenceDevices devices={devices} donorName={donorName} listeners={listeners} {...shared} />
      </Section>

      <Section title="Anonymous listener links">
        <AnonymousLinks presenceId={presenceId} invites={detail.invites} {...shared} />
      </Section>

      <Section title="NFC pads">
        <PresencePads presenceId={presenceId} pads={detail.keys} {...shared} />
      </Section>

      <details className="space-y-3">
        <summary className="cursor-pointer text-base font-medium">Link history ({detail.invites.length})</summary>
        <div className="pt-3">
          <LinkHistory invites={detail.invites} donorName={donorName} listeners={listeners} />
        </div>
      </details>
    </div>
  );
}
