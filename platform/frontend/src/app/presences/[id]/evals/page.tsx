"use client";

import { useEffect, useState } from "react";

import { api, type EvalStats } from "@/lib/api";
import { PresenceJobForm } from "@/components/custom/presence-evals";
import { usePresence } from "@/components/custom/presence/frame";

export default function Page() {
  const { presenceId } = usePresence();
  const [stats, setStats] = useState<EvalStats | null>(null);
  const [packs, setPacks] = useState<string[]>([]);
  const [packId, setPackId] = useState("");

  useEffect(() => {
    api.evalStats(presenceId).then(setStats).catch(() => setStats(null));
    api.packs().then((res) => {
      setPacks(res.packs);
      setPackId((current) => current || res.packs[0] || "");
    }).catch(() => setPacks([]));
  }, [presenceId]);

  return (
    <div className="space-y-6">
      <section className="space-y-2">
        <h2 className="text-base font-medium">Results</h2>
        <div className="grid gap-4 md:grid-cols-2">
          <div>
            <h3 className="text-sm font-medium">By pack</h3>
            <ul className="text-sm">
              {(stats?.packs ?? []).map((pack) => (
                <li key={pack.pack_id}>
                  {pack.pack_id} {pack.n_pass}/{pack.n_cases} {pack.status}
                </li>
              ))}
            </ul>
          </div>
          <div>
            <h3 className="text-sm font-medium">By rule</h3>
            <ul className="text-sm">
              {(stats?.rules ?? []).map((rule) => (
                <li key={rule.rule}>
                  {rule.rule} {rule.n_pass}/{rule.n_cases}
                </li>
              ))}
            </ul>
          </div>
        </div>
        {(stats?.flaky ?? []).length > 0 ? (
          <p className="text-sm">
            Flaky: {stats?.flaky.map((c) => `${c.case_id} (${c.n_fail} fail / ${c.n_pass} pass)`).join(", ")}
          </p>
        ) : null}
      </section>
      <PresenceJobForm presenceId={presenceId} packs={packs} packId={packId} onPackId={setPackId} />
    </div>
  );
}
