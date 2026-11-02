"use client";

import { useState } from "react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { ConfirmButton } from "@/components/custom/presence/access";
import { formatRelative, formatWhen } from "@/components/custom/presence/format";
import { api, type Device, type Listener, type NFCKey } from "@/lib/api";

/**
 * The app sign-ins on a presence. Each passkey sign-in or consumed code mints
 * one; revoking it signs that one device out and leaves the passkey alone.
 */
export function PresenceDevices({
  devices,
  donorName,
  listeners,
  busy,
  run,
}: {
  devices: Device[];
  donorName: string;
  listeners: Listener[];
  busy: boolean;
  run: (action: () => Promise<unknown>) => Promise<boolean>;
}) {
  const [showRevoked, setShowRevoked] = useState(false);
  const live = devices.filter((d) => d.revoked_at == null);
  const revoked = devices.filter((d) => d.revoked_at != null);
  const shown = showRevoked ? devices : live;

  const who = (d: Device) => {
    if (d.role === "donor") {
      return donorName;
    }
    if (d.listener_id) {
      return listeners.find((l) => l.id === d.listener_id)?.display_name ?? "Removed listener";
    }
    return "Anonymous listener";
  };

  return (
    <div className="space-y-2">
      {shown.length === 0 ? (
        <p className="text-muted-foreground text-sm">No one is signed in on any device.</p>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Who</TableHead>
              <TableHead>App</TableHead>
              <TableHead>Signed in</TableHead>
              <TableHead>Last used</TableHead>
              <TableHead className="w-0" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {shown.map((d) => (
              <TableRow key={d.id} className={d.revoked_at ? "text-muted-foreground" : undefined}>
                <TableCell>
                  <span className="flex items-center gap-2">
                    {who(d)}
                    <Badge variant="outline">{d.role}</Badge>
                    {d.passkey_id ? null : <Badge variant="outline">code</Badge>}
                  </span>
                </TableCell>
                <TableCell>
                  {d.client_version || d.client_platform
                    ? `${d.client_version || "unknown version"} · ${d.client_platform || "unknown platform"}`
                    : "—"}
                </TableCell>
                <TableCell>{formatWhen(d.created_at)}</TableCell>
                <TableCell>{d.last_used ? formatRelative(d.last_used) : "never"}</TableCell>
                <TableCell className="text-right">
                  {d.revoked_at ? (
                    <Badge variant="outline">signed out</Badge>
                  ) : (
                    <ConfirmButton
                      confirm="Sign this device out?"
                      onConfirm={() => run(() => api.revokeDevice(d.id))}
                      disabled={busy}
                    >
                      Sign out
                    </ConfirmButton>
                  )}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      {revoked.length > 0 ? (
        <Button type="button" size="xs" variant="link" className="px-0" onClick={() => setShowRevoked((v) => !v)}>
          {showRevoked ? "Hide signed-out devices" : `Show ${revoked.length} signed-out`}
        </Button>
      ) : null}
    </div>
  );
}

/** Physical NFC pads that open the presence. A pad names the presence, not a person. */
export function PresencePads({
  presenceId,
  pads,
  busy,
  run,
}: {
  presenceId: string;
  pads: NFCKey[];
  busy: boolean;
  run: (action: () => Promise<unknown>) => Promise<boolean>;
}) {
  const [adding, setAdding] = useState(false);
  const [uid, setUid] = useState("");
  const [publicId, setPublicId] = useState("");
  const [label, setLabel] = useState("");

  return (
    <div className="space-y-3">
      {pads.length === 0 ? (
        <p className="text-muted-foreground text-sm">No pads registered.</p>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Label</TableHead>
              <TableHead>UID</TableHead>
              <TableHead>Public id</TableHead>
              <TableHead>Last tapped</TableHead>
              <TableHead className="w-0" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {pads.map((key) => (
              <TableRow key={key.id} className={key.revoked_at ? "text-muted-foreground" : undefined}>
                <TableCell>{key.label || "—"}</TableCell>
                <TableCell className="font-mono text-xs">{key.uid}</TableCell>
                <TableCell className="font-mono text-xs">{key.public_id}</TableCell>
                <TableCell>{key.last_seen_at ? formatRelative(key.last_seen_at) : "never"}</TableCell>
                <TableCell className="text-right">
                  {key.revoked_at ? (
                    <Badge variant="outline">revoked</Badge>
                  ) : (
                    <ConfirmButton
                      confirm="Revoke this pad?"
                      onConfirm={() => run(() => api.revokeKey(key.id))}
                      disabled={busy}
                    >
                      Revoke
                    </ConfirmButton>
                  )}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}

      {adding ? (
        <form
          className="grid max-w-3xl gap-3 rounded-lg border p-3 sm:grid-cols-3"
          autoComplete="off"
          onSubmit={(e) => {
            e.preventDefault();
            void run(() => api.registerKey(presenceId, { uid, public_id: publicId, label })).then((ok) => {
              if (ok) {
                setUid("");
                setPublicId("");
                setLabel("");
                setAdding(false);
              }
            });
          }}
        >
          <div className="grid gap-1.5">
            <Label htmlFor="nfc-uid">UID</Label>
            <Input id="nfc-uid" placeholder="04A1B2C3D4E5F6" value={uid} onChange={(e) => setUid(e.target.value)} />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="nfc-public">Public id</Label>
            <Input id="nfc-public" value={publicId} onChange={(e) => setPublicId(e.target.value)} />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="nfc-label">Label</Label>
            <Input id="nfc-label" placeholder="Kitchen table" value={label} onChange={(e) => setLabel(e.target.value)} />
          </div>
          <div className="flex gap-2 sm:col-span-3">
            <Button type="submit" size="sm" disabled={busy || uid === "" || publicId === ""}>
              Register pad
            </Button>
            <Button type="button" size="sm" variant="ghost" onClick={() => setAdding(false)}>
              Cancel
            </Button>
          </div>
        </form>
      ) : (
        <Button type="button" size="sm" variant="outline" onClick={() => setAdding(true)}>
          Register a pad
        </Button>
      )}
    </div>
  );
}
