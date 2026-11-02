"use client";

import { useCallback, useEffect, useState } from "react";
import { QRCodeSVG } from "qrcode.react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { formatWhen } from "@/components/custom/presence/format";
import { api, type Invite, type Listener, type Passkey } from "@/lib/api";

import { CopyButton } from "./trace-span-render/copy-button";

/**
 * The donor and the named listeners of a presence, the enrollment links that
 * let each of them create a passkey, and the passkeys they hold.
 */
export function PresencePeople({
  presenceId,
  invites,
  onChange,
}: {
  presenceId: string;
  invites: Invite[];
  onChange: () => void;
}) {
  const [listeners, setListeners] = useState<Listener[]>([]);
  const [passkeys, setPasskeys] = useState<Passkey[]>([]);
  const [name, setName] = useState("");
  const [relationship, setRelationship] = useState("");
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(() => {
    Promise.all([api.listeners(presenceId), api.passkeys(presenceId)])
      .then(([l, p]) => {
        setListeners(l);
        setPasskeys(p);
      })
      .catch((err: unknown) => setError(err instanceof Error ? err.message : String(err)));
  }, [presenceId]);

  useEffect(load, [load]);

  async function run(action: () => Promise<unknown>) {
    setError(null);
    try {
      await action();
      load();
      onChange();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  const pendingFor = (listenerId: string | undefined, role: string) =>
    invites.find(
      (inv) =>
        inv.status === "pending" && inv.role === role && (inv.listener_id ?? "") === (listenerId ?? ""),
    );
  const keysFor = (listenerId: string | undefined, role: string) =>
    passkeys.filter((k) => k.role === role && (k.listener_id ?? "") === (listenerId ?? ""));

  return (
    <div className="space-y-6">
      {error ? <p className="text-destructive text-sm">{error}</p> : null}

      <PersonRow
        title="Donor"
        subtitle="The person this presence is about"
        invite={pendingFor(undefined, "donor")}
        keys={keysFor(undefined, "donor")}
        onEnroll={() => run(() => api.mintInvite(presenceId, "donor"))}
        onRevokeKey={(id) => run(() => api.revokePasskey(id))}
      />

      {listeners.map((l) => (
        <PersonRow
          key={l.id}
          title={l.display_name}
          subtitle={l.relationship || "Listener"}
          revoked={l.revoked_at != null}
          invite={pendingFor(l.id, "listener")}
          keys={keysFor(l.id, "listener")}
          onEnroll={() => run(() => api.mintInvite(presenceId, "listener", l.id))}
          onRevokeKey={(id) => run(() => api.revokePasskey(id))}
          onRevoke={() => run(() => api.revokeListener(l.id))}
        />
      ))}

      <form
        className="grid max-w-md gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          void run(async () => {
            await api.addListener(presenceId, { display_name: name, relationship });
            setName("");
            setRelationship("");
          });
        }}
      >
        <h3 className="text-sm font-medium">Add a listener</h3>
        <Label htmlFor="listener-name">Name</Label>
        <Input id="listener-name" value={name} onChange={(e) => setName(e.target.value)} />
        <Label htmlFor="listener-relationship">Relationship to the donor</Label>
        <Input
          id="listener-relationship"
          placeholder="daughter, successor at the mill"
          value={relationship}
          onChange={(e) => setRelationship(e.target.value)}
        />
        <Button type="submit" disabled={name.trim() === ""}>
          Add listener
        </Button>
      </form>
    </div>
  );
}

function PersonRow({
  title,
  subtitle,
  revoked = false,
  invite,
  keys,
  onEnroll,
  onRevokeKey,
  onRevoke,
}: {
  title: string;
  subtitle: string;
  revoked?: boolean;
  invite?: Invite;
  keys: Passkey[];
  onEnroll: () => void;
  onRevokeKey: (id: string) => void;
  onRevoke?: () => void;
}) {
  return (
    <div className="space-y-3 rounded-lg border p-4">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">{title}</span>
        <span className="text-muted-foreground text-sm">{subtitle}</span>
        {revoked ? <Badge variant="outline">revoked</Badge> : null}
        <span className="ml-auto flex gap-2">
          {!revoked ? (
            <Button type="button" size="sm" variant="secondary" onClick={onEnroll}>
              New enrollment link
            </Button>
          ) : null}
          {onRevoke && !revoked ? (
            <Button type="button" size="sm" variant="outline" onClick={onRevoke}>
              Revoke listener
            </Button>
          ) : null}
        </span>
      </div>

      {invite && !revoked ? (
        <div className="flex flex-wrap items-center gap-4">
          {invite.enroll_url ? (
            <div className="bg-background p-2">
              <QRCodeSVG value={invite.enroll_url} size={112} />
            </div>
          ) : null}
          <div className="min-w-0 space-y-1 text-sm">
            <p className="text-muted-foreground">Enrollment link, one use, until {formatWhen(invite.expires_at)}</p>
            <p className="flex items-center gap-2 break-all font-mono text-xs">
              {invite.enroll_url ?? invite.code}
              <CopyButton text={invite.enroll_url ?? invite.code} />
            </p>
          </div>
        </div>
      ) : null}

      <ul className="space-y-1 text-sm">
        {keys.length === 0 ? <li className="text-muted-foreground">No passkey yet.</li> : null}
        {keys.map((k) => (
          <li key={k.id} className="flex flex-wrap items-center gap-2">
            <Badge variant="outline">passkey</Badge>
            <span>{k.label}</span>
            <span className="text-muted-foreground">
              created {formatWhen(k.created_at)} · last used {formatWhen(k.last_used_at)}
            </span>
            {k.revoked_at ? (
              <Badge variant="outline">revoked</Badge>
            ) : (
              <Button type="button" size="sm" variant="outline" onClick={() => onRevokeKey(k.id)}>
                Revoke
              </Button>
            )}
          </li>
        ))}
      </ul>
    </div>
  );
}
