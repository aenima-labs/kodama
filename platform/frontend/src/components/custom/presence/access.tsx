"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { QRCodeSVG } from "qrcode.react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { formatRelative, formatWhen } from "@/components/custom/presence/format";
import { api, type Device, type Invite, type Listener, type Passkey } from "@/lib/api";

import { CopyButton } from "../trace-span-render/copy-button";

/** What an operator sees an invite as: the stored status, plus expiry. */
export type InviteState = "open" | "used" | "expired" | "cancelled";

export function inviteState(inv: Invite): InviteState {
  if (inv.status === "consumed") {
    return "used";
  }
  if (inv.status === "revoked") {
    return "cancelled";
  }
  return new Date(inv.expires_at).getTime() <= Date.now() ? "expired" : "open";
}

export function InviteStateBadge({ state }: { state: InviteState }) {
  switch (state) {
    case "open":
      return <Badge variant="warning">waiting</Badge>;
    case "used":
      return <Badge variant="success">used</Badge>;
    case "expired":
      return <Badge variant="outline">expired</Badge>;
    case "cancelled":
      return <Badge variant="outline">cancelled</Badge>;
  }
}

/** Who an invite is for, in words: the donor, a named listener, or nobody in particular. */
export function inviteFor(inv: Invite, donorName: string, listeners: Listener[]): string {
  if (inv.role === "donor") {
    return `${donorName} (donor)`;
  }
  if (inv.listener_id) {
    return listeners.find((l) => l.id === inv.listener_id)?.display_name ?? "Removed listener";
  }
  return "Anonymous listener";
}

/** The listeners, passkeys and devices of a presence, reloaded together. */
export function useAccess(presenceId: string, tick: number) {
  const [listeners, setListeners] = useState<Listener[]>([]);
  const [passkeys, setPasskeys] = useState<Passkey[]>([]);
  const [devices, setDevices] = useState<Device[]>([]);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    Promise.all([api.listeners(presenceId), api.passkeys(presenceId), api.devices(presenceId)])
      .then(([l, p, d]) => {
        if (!cancelled) {
          setListeners(l);
          setPasskeys(p);
          setDevices(d ?? []);
          setError(null);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : String(err));
        }
      });
    return () => {
      cancelled = true;
    };
  }, [presenceId, tick]);

  return { listeners, passkeys, devices, error };
}

/**
 * Runs a platform action, reports its error, and reloads the page data after.
 * busy is true while any action is in flight so buttons can't double-mint;
 * run resolves to whether the action succeeded.
 */
export function useAction(reload: () => void) {
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const run = useCallback(
    async (action: () => Promise<unknown>): Promise<boolean> => {
      setError(null);
      setBusy(true);
      try {
        await action();
        return true;
      } catch (err) {
        setError(err instanceof Error ? err.message : String(err));
        return false;
      } finally {
        setBusy(false);
        reload();
      }
    },
    [reload],
  );

  return { run, busy, error };
}

/**
 * A button that asks once more before acting: the first click arms it, the
 * second within a few seconds runs it.
 */
export function ConfirmButton({
  children,
  confirm,
  onConfirm,
  disabled,
}: {
  children: React.ReactNode;
  confirm: string;
  onConfirm: () => void;
  disabled?: boolean;
}) {
  const [armed, setArmed] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => () => {
    if (timer.current) {
      clearTimeout(timer.current);
    }
  }, []);

  return (
    <Button
      type="button"
      size="sm"
      variant={armed ? "destructive" : "ghost"}
      className={armed ? undefined : "text-muted-foreground hover:text-destructive"}
      disabled={disabled}
      onClick={() => {
        if (armed) {
          setArmed(false);
          onConfirm();
          return;
        }
        setArmed(true);
        timer.current = setTimeout(() => setArmed(false), 4000);
      }}
    >
      {armed ? confirm : children}
    </Button>
  );
}

/**
 * One open invite: its QR and link to hand over, when it lapses, and the
 * controls to replace, email or cancel it. Without a configured app URL there
 * is no link, only the code, and the panel says so. Email shows only where
 * the environment can send it.
 */
export function LinkPanel({
  invite,
  busy,
  onReplace,
  onCancel,
  onEmail,
}: {
  invite: Invite;
  busy: boolean;
  onReplace?: () => void;
  onCancel: () => void;
  onEmail?: (to: string, note: string) => Promise<boolean>;
}) {
  const link = invite.enroll_url;
  const [emailing, setEmailing] = useState(false);
  const canEmail = Boolean(link && invite.can_email && onEmail);
  return (
    <div className="bg-muted/40 flex flex-wrap items-start gap-4 rounded-lg border p-3">
      {link ? (
        <div className="rounded-md bg-white p-2">
          <QRCodeSVG value={link} size={104} />
        </div>
      ) : null}
      <div className="min-w-0 flex-1 space-y-2">
        <div className="flex items-center gap-2">
          <span className="text-sm font-medium">Enrollment link</span>
          <InviteStateBadge state="open" />
        </div>
        {link ? (
          <p className="flex min-w-0 items-center gap-1 font-mono text-xs">
            <span className="truncate" title={link}>
              {link}
            </span>
            <CopyButton text={link} />
          </p>
        ) : (
          <div className="space-y-1">
            <p className="flex items-center gap-1 font-mono text-base">
              {invite.code}
              <CopyButton text={invite.code} />
            </p>
            <p className="text-warning text-xs">
              This environment has no {invite.role} app URL configured, so there is no link to share. Open the{" "}
              {invite.role} app with <span className="font-mono">?enroll={invite.code}</span>.
            </p>
          </div>
        )}
        <p className="text-muted-foreground text-xs">
          Works once · expires {formatRelative(invite.expires_at)} ({formatWhen(invite.expires_at)})
        </p>
        {invite.email && invite.emailed_at ? (
          <p className="text-muted-foreground text-xs">
            Emailed to <span className="text-foreground">{invite.email}</span> · {formatRelative(invite.emailed_at)}
          </p>
        ) : null}
        {canEmail && emailing && onEmail ? (
          <EmailLinkForm
            formId={invite.id}
            initialTo={invite.email ?? ""}
            busy={busy}
            onSend={(to, note) =>
              onEmail(to, note).then((ok) => {
                if (ok) {
                  setEmailing(false);
                }
                return ok;
              })
            }
            onClose={() => setEmailing(false)}
          />
        ) : null}
        <div className="flex flex-wrap gap-1">
          {canEmail && !emailing ? (
            <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() => setEmailing(true)}>
              {invite.emailed_at ? "Email again" : "Email link"}
            </Button>
          ) : null}
          {onReplace ? (
            <Button type="button" size="sm" variant="outline" disabled={busy} onClick={onReplace}>
              Replace link
            </Button>
          ) : null}
          <ConfirmButton confirm="Cancel this link?" onConfirm={onCancel} disabled={busy}>
            Cancel link
          </ConfirmButton>
        </div>
      </div>
    </div>
  );
}

// Keeps password managers from filling the operator's own address.
const NO_AUTOFILL = {
  autoComplete: "off",
  "data-lpignore": "true",
  "data-1p-ignore": "true",
  "data-bwignore": "true",
  "data-form-type": "other",
} as const;

/**
 * Sends the branded invite email: the recipient's address and an optional
 * personal note, which the email shows above the button.
 */
function EmailLinkForm({
  formId,
  initialTo,
  busy,
  onSend,
  onClose,
}: {
  formId: string;
  initialTo: string;
  busy: boolean;
  onSend: (to: string, note: string) => Promise<boolean>;
  onClose: () => void;
}) {
  const [to, setTo] = useState(initialTo);
  const [note, setNote] = useState("");
  const valid = /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(to.trim());

  return (
    <form
      className="bg-background grid gap-2 rounded-md border p-3"
      autoComplete="off"
      onSubmit={(e) => {
        e.preventDefault();
        if (valid) {
          void onSend(to.trim(), note.trim());
        }
      }}
    >
      <div className="grid gap-1.5">
        <Label htmlFor={`invite-email-${formId}`}>Send to</Label>
        <Input
          id={`invite-email-${formId}`}
          name="invite-recipient"
          type="email"
          placeholder="name@example.com"
          value={to}
          onChange={(e) => setTo(e.target.value)}
          autoFocus
          {...NO_AUTOFILL}
        />
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor={`invite-note-${formId}`}>Personal note (optional)</Label>
        <Textarea
          id={`invite-note-${formId}`}
          name="invite-note"
          rows={3}
          maxLength={2000}
          placeholder="Shown in the email above the button"
          value={note}
          onChange={(e) => setNote(e.target.value)}
          {...NO_AUTOFILL}
        />
      </div>
      <p className="text-muted-foreground text-xs">
        A Kodama email with this link, its expiry, and how the passkey works.
      </p>
      <div className="flex gap-1">
        <Button type="submit" size="sm" disabled={busy || !valid}>
          Send email
        </Button>
        <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={onClose}>
          Cancel
        </Button>
      </div>
    </form>
  );
}
