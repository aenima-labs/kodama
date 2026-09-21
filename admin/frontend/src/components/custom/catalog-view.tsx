"use client";

import { useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { api, type Presence } from "@/lib/api";

export function CatalogView() {
  const router = useRouter();
  const [presences, setPresences] = useState<Presence[] | null>(null);
  const [filter, setFilter] = useState("");
  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    let cancelled = false;
    api
      .listPresences()
      .then((list) => {
        if (!cancelled) {
          setPresences(list);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err : new Error(String(err)));
        }
      });
    return () => {
      cancelled = true;
    };
  }, []);

  if (error) {
    throw error;
  }

  const rows = useMemo(() => {
    if (presences === null) {
      return [];
    }
    const q = filter.trim().toLowerCase();
    if (q === "") {
      return presences;
    }
    return presences.filter((p) =>
      [p.display_name, p.slug, p.status, p.notes].join(" ").toLowerCase().includes(q),
    );
  }, [filter, presences]);

  if (presences === null) {
    return <p className="text-muted-foreground text-sm">Loading catalog…</p>;
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-lg font-semibold">Presences</h1>
          <p className="text-muted-foreground text-sm">Catalog of real presences.</p>
        </div>
        <Button asChild>
          <Link href="/presences/new">Register</Link>
        </Button>
      </div>
      <Input
        placeholder="Filter by name, slug, status"
        value={filter}
        onChange={(e) => setFilter(e.target.value)}
      />
      {rows.length === 0 ? (
        <p className="text-muted-foreground text-sm">No presences match.</p>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Name</TableHead>
              <TableHead>Slug</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Notes</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((p) => (
              <TableRow
                key={p.id}
                className="cursor-pointer"
                onClick={() => router.push(`/presences/${p.id}`)}
              >
                <TableCell>{p.display_name}</TableCell>
                <TableCell className="font-mono text-xs">{p.slug}</TableCell>
                <TableCell>
                  <Badge variant="outline">{p.status}</Badge>
                </TableCell>
                <TableCell className="text-muted-foreground max-w-sm truncate text-sm">
                  {p.notes}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </div>
  );
}
