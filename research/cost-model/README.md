# Cost model

What a presence costs, fixed and marginal, in three setups (a box in each family's home, hosted with third-party models, hosted with only models we run) at 1, 10 and 100 presences, plus the platform as deployed and scaled to zero. The write-up is [`docs/07-cost-model.md`](../../docs/07-cost-model.md).

- `inputs.yaml`: prices (each with its source and date), measured usage, and the assumptions to argue about.
- `costs.py`: the calculator. `uv run python research/cost-model/costs.py` prints every table; `--section <name>` prints one (`summary`, `platform`, `setups`, `boxes`, `gpuhours`, `measured`, `hosted`, `donor`, `fixed`, `scale`, `eu`, `selfhost`, `local`, `tiers`). The doc's tables are pasted from these.
- `usage.md`: where the measured usage comes from (Managed Prometheus on hosted dev) and how to query it again.
- `check.py`: the monthly check of the bills against the model (below). Its records are in `checks/`.
- `sheet.py`: builds the spreadsheet version (`uv run --with openpyxl python research/cost-model/sheet.py`). It adds our prices and margins (INSEAD deck v6), thresholds, timeframes and the deck's 2027–2031 plan. It was imported into the [Kodama Presence Economics](https://claude.ai/artifact/2F8J9cweQFuaYcapMEP44z) Sheet; its docstring says what was added there by hand.

Prices change: Gemini 3.8 Flash doubles on 1 Jan 2027, and GPU and memory prices moved a lot in 2026. The platform's scaled-to-zero column is a target until the cost-optimization work (started 1 Dec 2026) reports real numbers; replace `setups.platform_zero` then. Re-read a source before relying on a number, and update its entry with the new date.

## The monthly check

`check.py` puts each provider's bill for a month next to what the model expects, and flags a line when the two differ by more than `check.tolerance` in `inputs.yaml` (now $5 and 15%):

```bash
gcloud auth login
uv run python research/cost-model/check.py --month 2026-11           # print the report
uv run python research/cost-model/check.py --month 2026-11 --write   # and write checks/2026-11.md
```

It exits 1 when a line is flagged. A workflow opens the month's ticket on the 2nd (`.github/workflows/cost-check.yml`).

**Expected** is made of:
- **Metered usage × list price.** The counters kodama-api exports to Managed Prometheus, summed over the month for every presence, real and eval, and priced at `prices` in `inputs.yaml`. Prices that change on a date (Gemini 3.8 Flash on 1 Jan 2027) are in `check.dated_prices`, and the report shows what the month would cost at the new price. A model without a price is listed, not guessed. A model with a cache-write price (Anthropic's, and OpenAI's from GPT-5.6) is a range: the counter's uncached input includes cache writes, which cost more, and does not say how many there were, so the low end prices them all as plain input and the high end all as writes. Kodama's Anthropic classifiers mark nothing for caching, so they are priced as plain input.
- **The plans and fixed lines the model assumes:** ElevenLabs Creator, LiveKit Build, the GCP platform as deployed or scaled to zero (`check.platform_state`), Apple and Workspace.

Only Kodama's part of a shared account is compared: the Anthropic workspaces and OpenAI projects in `check.accounts`. Lines elsewhere on the account (the chernov-consulting workspace) are listed apart.

Usage that bypasses kodama-api is in the bills but not in the counters: Circumstances' judge calls, local development, probes, and anything else on Kodama's keys. For Anthropic and OpenAI the report sets the bill's tokens against the counters, by model for the month and then each day on which they differ by more than 5%; the bill's cache writes show where in the range the month fell. A day that is billed well above metered is traffic from outside kodama-api; the month's yaml notes say whose.

**Billed** comes from the provider's API where a credential exists, else from `checks/<month>.yaml`, copied by hand from the dashboard the report names. An entry there wins over the API.

| bill | read through | needs, once |
|---|---|---|
| Anthropic | Usage and Cost Analytics API: cost by API key and model, tokens by day | An Admin API key, in the keychain as `kodama-anthropic-admin-key` |
| OpenAI | Organization costs and usage APIs: cost by project and line item, tokens by day and model | An Admin key that can read usage, in the keychain as `kodama-openai-admin-key` |
| GCP, incl. Vertex AI | The Cloud Billing export to BigQuery, by service | The standard usage cost export of billing account 0188DE-B648CB-F7E3BE, into `kodama-500509.billing_export` (EU, so it holds the month before it was turned on as well); the table is `check.gcp_billing_export` |
| ElevenLabs | The subscription and usage endpoints: plan, credits, characters | The app's key (`kodama-elevenlabs-api-key` in Secret Manager) with the `user_read` permission |
| LiveKit Cloud | The dashboard only: the Analytics API needs the Scale plan and covers 7 days | — |
| Apple, Google Workspace | Their invoices | — |

A key is read from an environment variable (`ANTHROPIC_ADMIN_KEY`, `OPENAI_ADMIN_KEY`, `ELEVENLABS_API_KEY`), then the macOS keychain, then Secret Manager, and never printed. Admin keys belong in the keychain, not in Secret Manager: kodama-api's and the platform's service accounts can read every secret in the project. To add one, copy the key and run `security add-generic-password -U -a "$USER" -s kodama-openai-admin-key -w "$(pbpaste)"`, then clear the clipboard with `pbcopy </dev/null`. Pass the key this way, not at the prompt `-w` gives without a value: that prompt keeps only the first 128 characters, and OpenAI's admin keys are longer.

The `billing_export` dataset is not in terraform: the deploy account has no BigQuery role, and the export covers every project on the billing account, not only Kodama's. So only project owners and the export's own account (`billing-export-bigquery@system.gserviceaccount.com`) can read it; the project's Editor and Viewer groups were taken off its access list. The check counts `kodama-500509` and lists the other projects apart.

A GCP invoice month runs on Pacific time, so November's runs to 1 Dec 08:00 UTC, while the meter counts UTC days. The export loads usage hourly, a few hours late, and a new export backfills the month before it at its own pace; the check reads the bill only once the table holds usage to within 3 hours of the invoice month's end, and otherwise says how far it got.

ElevenLabs' API does not list past invoices, but its subscription carries the next one, with tax and discounts; that is the month's bill, since a month without a plan change costs the same. Without a next invoice the bill is the plan's price from `inputs.yaml`, and a plan without a price there goes in by hand. Its plan is counted in credits over a period from the 15th, not in characters per calendar month; the report converts at the month's credits per character.

A month's yaml, with every field optional except `amount`:

```yaml
platform: deployed            # or zero, overriding check.platform_state
bills:
  gcp:
    amount: 192.72
    currency: EUR             # USD or EUR (at check.eur_usd, or eur_usd: here)
    lines: {Vertex AI: 9.10}  # by service; Vertex AI is compared with the metered Gemini usage
    read_on: 2026-12-02
    source: "console Billing → Reports, by service"
  livekit: {amount: 0, currency: USD, plan: build, participant minutes: 1443, downstream GB: 1, read_on: 2026-12-02}
notes: |
  Why each flagged line differs, or the ticket that will find out.
```
