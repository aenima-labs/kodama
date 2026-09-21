"use client";

import { useMemo, useState } from "react";
import { useRouter } from "next/navigation";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { api } from "@/lib/api";
import { donorSlug } from "@/lib/slug";

export function RegisterPresenceForm() {
  const router = useRouter();
  const [displayName, setDisplayName] = useState("");
  const [notes, setNotes] = useState("");
  const [pending, setPending] = useState(false);
  const slug = useMemo(() => {
    try {
      return displayName.trim() === "" ? "" : donorSlug(displayName);
    } catch {
      return "";
    }
  }, [displayName]);

  async function onSubmit(e: React.FormEvent) {
    e.preventDefault();
    const computed = donorSlug(displayName);
    setPending(true);
    const created = await api.createPresence({
      slug: computed,
      display_name: displayName.trim(),
      notes,
    });
    router.push(`/presences/${created.id}`);
  }

  return (
    <form className="max-w-md space-y-4" onSubmit={onSubmit}>
      <div>
        <h1 className="text-lg font-semibold">Register presence</h1>
        <p className="text-muted-foreground text-sm">Slug is derived as donor- plus a sanitized name.</p>
      </div>
      <div className="space-y-2">
        <Label htmlFor="display-name">Display name</Label>
        <Input
          id="display-name"
          value={displayName}
          onChange={(e) => setDisplayName(e.target.value)}
          required
        />
      </div>
      <div className="space-y-2">
        <Label htmlFor="slug">Slug</Label>
        <Input id="slug" value={slug} readOnly className="font-mono text-sm" />
      </div>
      <div className="space-y-2">
        <Label htmlFor="notes">Notes</Label>
        <Textarea id="notes" value={notes} onChange={(e) => setNotes(e.target.value)} />
      </div>
      <Button type="submit" disabled={pending || slug === ""}>
        Create
      </Button>
    </form>
  );
}
