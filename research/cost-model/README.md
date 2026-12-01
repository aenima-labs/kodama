# Cost model

What a presence costs, fixed and marginal, in three setups (a box in each family's home, hosted with third-party models, hosted with only models we run) at 1, 10 and 100 presences, plus the platform as deployed and scaled to zero. The write-up is [`docs/07-cost-model.md`](../../docs/07-cost-model.md).

- `inputs.yaml`: prices (each with its source and date), measured usage, and the assumptions to argue about.
- `costs.py`: the calculator. `uv run python research/cost-model/costs.py` prints every table; `--section <name>` prints one (`summary`, `platform`, `setups`, `boxes`, `gpuhours`, `measured`, `hosted`, `donor`, `fixed`, `scale`, `eu`, `selfhost`, `local`, `tiers`). The doc's tables are pasted from these.
- `usage.md`: where the measured usage comes from (Managed Prometheus on hosted dev) and how to query it again.

Prices change: Gemini 3.8 Flash doubles on 1 Jan 2027, and GPU and memory prices moved a lot in 2026. The platform's scaled-to-zero column is a target until the cost-optimization work (started 1 Dec 2026) reports real numbers; replace `setups.platform_zero` then. Re-read a source before relying on a number, and update its entry with the new date.
