"use client";

import { useState } from "react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { PresenceAccess } from "@/components/custom/presence-access";
import { PresencePeople } from "@/components/custom/presence-people";
import { usePresence } from "@/components/custom/presence/frame";
import { api } from "@/lib/api";
import { formatWhen } from "@/components/custom/presence/format";

export default function Page() {
  const { presenceId, detail, summary, reload } = usePresence();
  const [uid, setUid] = useState("");
  const [publicId, setPublicId] = useState("");
  const [label, setLabel] = useState("");

  async function registerPad() {
    await api.registerKey(presenceId, { uid, public_id: publicId, label });
    setUid("");
    setPublicId("");
    setLabel("");
    reload();
  }

  return (
    <div className="space-y-8">
      <section className="space-y-2">
        <h2 className="text-base font-medium">People and passkeys</h2>
        <PresencePeople presenceId={presenceId} invites={detail.invites} onChange={reload} />
      </section>
      <section className="space-y-2">
        <h2 className="text-base font-medium">Invites</h2>
        <PresenceAccess
          presenceId={presenceId}
          invites={detail.invites}
          onMinted={() => reload()}
        />
      </section>
      <section className="space-y-2">
        <h2 className="text-base font-medium">Devices</h2>
        <ul className="space-y-2 text-sm">
          {(summary?.devices ?? []).length === 0 ? <li className="text-muted-foreground">No devices yet.</li> : null}
          {(summary?.devices ?? []).map((device) => (
            <li key={device.id} className="flex flex-wrap items-center gap-2">
              <Badge variant="outline">{device.role}</Badge>
              <span>{device.client_version || "unknown app"} {device.client_platform}</span>
              <span className="text-muted-foreground">last used {formatWhen(device.last_used)}</span>
              {device.revoked_at ? (
                <Badge variant="outline">revoked</Badge>
              ) : (
                <Button type="button" variant="outline" size="sm" onClick={() => api.revokeDevice(device.id).then(reload)}>
                  Revoke
                </Button>
              )}
            </li>
          ))}
        </ul>
      </section>
      <section className="space-y-3">
        <h2 className="text-base font-medium">NFC pads</h2>
        <div className="grid max-w-md gap-2">
          <Label htmlFor="nfc-uid">UID</Label>
          <Input id="nfc-uid" value={uid} onChange={(e) => setUid(e.target.value)} />
          <Label htmlFor="nfc-public">Public id</Label>
          <Input id="nfc-public" value={publicId} onChange={(e) => setPublicId(e.target.value)} />
          <Label htmlFor="nfc-label">Label</Label>
          <Input id="nfc-label" value={label} onChange={(e) => setLabel(e.target.value)} />
          <Button type="button" onClick={registerPad} disabled={uid === "" || publicId === ""}>
            Register pad
          </Button>
        </div>
        <ul className="space-y-2 text-sm">
          {detail.keys.length === 0 ? <li className="text-muted-foreground">No pads registered.</li> : null}
          {detail.keys.map((key) => (
            <li key={key.id} className="flex flex-wrap items-center gap-2">
              <span>{key.label || key.public_id}</span>
              <span className="font-mono text-xs">{key.uid}</span>
              <span className="text-muted-foreground">seen {formatWhen(key.last_seen_at)}</span>
              {key.revoked_at ? (
                <Badge variant="outline">revoked</Badge>
              ) : (
                <Button type="button" variant="outline" size="sm" onClick={() => api.revokeKey(key.id).then(reload)}>
                  Revoke
                </Button>
              )}
            </li>
          ))}
        </ul>
      </section>
    </div>
  );
}
