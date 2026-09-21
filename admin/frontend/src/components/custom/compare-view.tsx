"use client";

import { useEffect, useState } from "react";
import Link from "next/link";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { api, type RunComparison } from "@/lib/api";

export function CompareView({
  presenceId,
  a,
  b,
}: {
  presenceId: string;
  a: string;
  b: string;
}) {
  const [cmp, setCmp] = useState<RunComparison | null>(null);
  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    api
      .compare(a, b)
      .then(setCmp)
      .catch((err: unknown) => setError(err instanceof Error ? err : new Error(String(err))));
  }, [a, b]);

  if (error) {
    throw error;
  }

  if (cmp === null) {
    return <p className="text-muted-foreground text-sm">Loading comparison…</p>;
  }

  return (
    <div className="space-y-4">
      <Button asChild variant="ghost" size="sm">
        <Link href={`/presences/${presenceId}`}>Back</Link>
      </Button>
      <h1 className="text-lg font-semibold">Compare</h1>
      <p className="text-muted-foreground font-mono text-xs">
        {cmp.a.id.slice(0, 8)} → {cmp.b.id.slice(0, 8)}
      </p>
      <p className="text-sm">
        fixed {cmp.summary.fixed} · regressed {cmp.summary.regressed} · same {cmp.summary.same} ·
        only A {cmp.summary.only_a} · only B {cmp.summary.only_b}
      </p>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Case</TableHead>
            <TableHead>Change</TableHead>
            <TableHead>New failures</TableHead>
            <TableHead>Resolved</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {cmp.cases.map((c) => (
            <TableRow key={c.case_id}>
              <TableCell className="font-mono text-xs">{c.case_id}</TableCell>
              <TableCell>
                <Badge variant="outline">{c.change}</Badge>
              </TableCell>
              <TableCell className="font-mono text-xs">{c.new_failures.join(", ")}</TableCell>
              <TableCell className="font-mono text-xs">{c.resolved_failures.join(", ")}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}
