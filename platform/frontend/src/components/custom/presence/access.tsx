"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { QRCodeSVG } from "qrcode.react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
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
 * controls to replace or cancel it. Without a configured app URL there is no
 * link, only the code, and the panel says so.
 */
export function LinkPanel({
  invite,
  busy,
  onReplace,
  onCancel,
}: {
  invite: Invite;
  busy: boolean;
  onReplace?: () => void;
  onCancel: () => void;
}) {
  const link = invite.enroll_url;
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
        <div className="flex flex-wrap gap-1">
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
