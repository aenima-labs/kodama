"use client";

import { useState } from "react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardAction, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ConfirmButton, LinkPanel, inviteState } from "@/components/custom/presence/access";
import { formatRelative, formatWhen } from "@/components/custom/presence/format";
import { api, type Device, type Invite, type Listener, type Passkey } from "@/lib/api";

// Keeps password managers from offering to fill a person's name as a login.
const NO_AUTOFILL = {
  autoComplete: "off",
  "data-lpignore": "true",
  "data-1p-ignore": "true",
  "data-bwignore": "true",
  "data-form-type": "other",
} as const;

/**
 * The donor and the named listeners of a presence. Each person card holds
 * everything about how that person signs in: their open enrollment link,
 * their passkeys, and how many devices those passkeys are signed in on.
 */
export function PresencePeople({
  presenceId,
  donorName,
  invites,
  listeners,
  passkeys,
  devices,
  busy,
  run,
}: {
  presenceId: string;
  donorName: string;
  invites: Invite[];
  listeners: Listener[];
  passkeys: Passkey[];
  devices: Device[];
  busy: boolean;
  run: (action: () => Promise<unknown>) => Promise<boolean>;
}) {
  const openFor = (role: string, listenerId?: string) =>
    invites.filter(
      (inv) =>
        inv.role === role &&
        (inv.listener_id ?? "") === (listenerId ?? "") &&
        inviteState(inv) === "open",
    );
  const keysFor = (role: string, listenerId?: string) =>
    passkeys.filter((k) => k.role === role && (k.listener_id ?? "") === (listenerId ?? ""));

  // A new link replaces every open one for the same person, so only one code
  // can ever be in circulation for them.
  const mint = (role: string, listenerId?: string) =>
    run(async () => {
      for (const inv of openFor(role, listenerId)) {
        await api.revokeInvite(inv.id);
      }
      await api.mintInvite(presenceId, role, listenerId);
    });
  const cancel = (role: string, listenerId?: string) =>
    run(async () => {
      for (const inv of openFor(role, listenerId)) {
        await api.revokeInvite(inv.id);
      }
    });

  const emailLink = (inviteId: string, to: string, note: string) =>
    run(() => api.emailInvite(inviteId, { to, ...(note ? { note } : {}) }));

  const active = listeners.filter((l) => l.revoked_at == null);
  const removed = listeners.filter((l) => l.revoked_at != null);

  return (
    <div className="space-y-4">
      <div className="grid items-start gap-4 xl:grid-cols-2">
        <PersonCard
          name={donorName}
          role="Donor"
          subtitle="The person this presence is about"
          open={openFor("donor")}
          keys={keysFor("donor")}
          devices={devices}
          busy={busy}
          onMint={() => mint("donor")}
          onCancel={() => cancel("donor")}
          onEmail={emailLink}
          onRevokeKey={(id) => run(() => api.revokePasskey(id))}
          onAdminKey={(id, admin) => run(() => api.setPasskeyAdmin(id, admin))}
        />
        {active.map((l) => (
          <PersonCard
            key={l.id}
            name={l.display_name}
            role="Listener"
            subtitle={l.relationship || "No relationship given"}
            open={openFor("listener", l.id)}
            keys={keysFor("listener", l.id)}
            devices={devices}
            busy={busy}
            onMint={() => mint("listener", l.id)}
            onCancel={() => cancel("listener", l.id)}
            onEmail={emailLink}
            onRevokeKey={(id) => run(() => api.revokePasskey(id))}
            onAdminKey={(id, admin) => run(() => api.setPasskeyAdmin(id, admin))}
            onRemove={() => run(() => api.revokeListener(l.id))}
          />
        ))}
        <AddListener
          busy={busy}
          onAdd={(name, relationship) =>
            run(async () => {
              const l = await api.addListener(presenceId, { display_name: name, relationship });
              await api.mintInvite(presenceId, "listener", l.id);
            })
          }
        />
      </div>

      {removed.length > 0 ? (
        <details className="text-sm">
          <summary className="text-muted-foreground cursor-pointer">
            Removed listeners ({removed.length})
          </summary>
          <ul className="text-muted-foreground mt-2 space-y-1 pl-4">
            {removed.map((l) => (
              <li key={l.id}>
                {l.display_name}
                {l.relationship ? ` · ${l.relationship}` : ""} · removed {formatWhen(l.revoked_at)}
              </li>
            ))}
          </ul>
        </details>
      ) : null}
    </div>
  );
}

function PersonCard({
  name,
  role,
  subtitle,
  open,
  keys,
  devices,
  busy,
  onMint,
  onCancel,
  onEmail,
  onRevokeKey,
  onAdminKey,
  onRemove,
}: {
  name: string;
  role: "Donor" | "Listener";
  subtitle: string;
  open: Invite[];
  keys: Passkey[];
  devices: Device[];
  busy: boolean;
  onMint: () => void;
  onCancel: () => void;
  onEmail: (inviteId: string, to: string, note: string) => Promise<boolean>;
  onRevokeKey: (id: string) => void;
  onAdminKey: (id: string, admin: boolean) => void;
  onRemove?: () => void;
}) {
  const live = keys.filter((k) => k.revoked_at == null);
  const revoked = keys.filter((k) => k.revoked_at != null);
  const link = open[0];

  return (
    <Card>
      <CardHeader className="border-b">
        <CardTitle className="flex flex-wrap items-center gap-2">
          {name}
          <Badge variant="outline">{role}</Badge>
        </CardTitle>
        <CardDescription>{subtitle}</CardDescription>
        <CardAction>
          {live.length > 0 ? (
            <Badge variant="success">signed in</Badge>
          ) : link ? (
            <Badge variant="warning">link waiting</Badge>
          ) : (
            <Badge variant="outline">no access</Badge>
          )}
        </CardAction>
      </CardHeader>

      <CardContent className="flex-1 space-y-3">
        {link ? (
          <LinkPanel
            invite={link}
            busy={busy}
            onReplace={onMint}
            onCancel={onCancel}
            onEmail={(to, note) => onEmail(link.id, to, note)}
          />
        ) : null}

        {live.length === 0 && !link ? (
          <p className="text-muted-foreground">
            {name} cannot sign in yet. Create an enrollment link and send it to them: opening it on their
            phone or laptop saves a passkey that opens this presence directly.
          </p>
        ) : null}

        {live.length > 0 ? (
          <ul className="divide-y">
            {live.map((k) => {
              const signedIn = devices.filter((d) => d.passkey_id === k.id && d.revoked_at == null).length;
              return (
                <li key={k.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2 first:pt-0 last:pb-0">
                  <div className="min-w-0 flex-1">
                    <p className="flex min-w-0 items-center gap-2">
                      <span className="truncate">Passkey · {k.label}</span>
                      {k.admin ? <Badge variant="secondary">admin</Badge> : null}
                    </p>
                    <p className="text-muted-foreground text-xs">
                      Created {formatWhen(k.created_at)} · last used{" "}
                      {k.last_used_at ? formatRelative(k.last_used_at) : "never"} · {signedIn}{" "}
                      {signedIn === 1 ? "device" : "devices"}
                    </p>
                  </div>
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    disabled={busy}
                    title={
                      k.admin
                        ? "Open only this presence again"
                        : "Open every presence: the app shows the presence picker after unlock"
                    }
                    onClick={() => onAdminKey(k.id, !k.admin)}
                  >
                    {k.admin ? "Remove admin" : "Make admin"}
                  </Button>
                  <ConfirmButton confirm="Sign out everywhere?" onConfirm={() => onRevokeKey(k.id)} disabled={busy}>
                    Revoke
                  </ConfirmButton>
                </li>
              );
            })}
          </ul>
        ) : null}

        {revoked.length > 0 ? (
          <p className="text-muted-foreground text-xs">
            {revoked.length} revoked {revoked.length === 1 ? "passkey" : "passkeys"}
          </p>
        ) : null}
      </CardContent>

      {link && !onRemove ? null : (
        <CardFooter className="gap-2">
          {link ? null : (
            <Button
              type="button"
              size="sm"
              variant={live.length === 0 ? "default" : "outline"}
              disabled={busy}
              onClick={onMint}
            >
              {live.length === 0 ? "Create enrollment link" : "Add another passkey"}
            </Button>
          )}
          {onRemove ? (
            <span className="ml-auto">
              <ConfirmButton confirm="Remove and sign out?" onConfirm={onRemove} disabled={busy}>
                Remove listener
              </ConfirmButton>
            </span>
          ) : null}
        </CardFooter>
      )}
    </Card>
  );
}

function AddListener({
  busy,
  onAdd,
}: {
  busy: boolean;
  onAdd: (name: string, relationship: string) => Promise<boolean>;
}) {
  const [name, setName] = useState("");
  const [relationship, setRelationship] = useState("");

  return (
    <Card className="bg-transparent ring-0 outline-1 outline-dashed outline-foreground/20">
      <CardHeader>
        <CardTitle>Add a listener</CardTitle>
        <CardDescription>
          Someone the donor wants to talk to this presence. Kodama knows who they are and remembers their
          conversations, apart from everyone else&apos;s. They get an enrollment link right away.
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form
          className="grid gap-3 sm:grid-cols-2"
          autoComplete="off"
          onSubmit={(e) => {
            e.preventDefault();
            void onAdd(name.trim(), relationship.trim()).then((ok) => {
              if (ok) {
                setName("");
                setRelationship("");
              }
            });
          }}
        >
          <div className="grid gap-1.5">
            <Label htmlFor="listener-name">Name</Label>
            <Input
              id="listener-name"
              name="listener-display-name"
              placeholder="Full name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              {...NO_AUTOFILL}
            />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="listener-relationship">Relationship to the donor</Label>
            <Input
              id="listener-relationship"
              name="listener-relationship"
              placeholder="daughter, successor at the mill"
              value={relationship}
              onChange={(e) => setRelationship(e.target.value)}
              {...NO_AUTOFILL}
            />
          </div>
          <div className="sm:col-span-2">
            <Button type="submit" size="sm" disabled={busy || name.trim() === ""}>
              Add listener and create link
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>
  );
}
