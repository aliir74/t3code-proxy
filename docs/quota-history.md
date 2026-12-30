# Quota history

The recorder polls supported accounts and stores their usage on the hub. **Overview** uses
these readings to chart remaining quota and forecast when a pool could run dry.
[Soonest-reset-first routing](routing.md#soonest-reset-first) can use the recorded limits
to skip spent accounts. Changing a forecast never changes how the hub routes requests.

## On the Overview page

**Overview** puts each provider's main quota window on a shared timeline. Choose **24h**,
**7d**, or **14d** to change the range. Hover or use the arrow keys to compare balances
at the same time. Select a provider name to filter **Accounts** and **Reset schedule**.
The schedule groups each account's next main-window reset by date. A full account on
the largest plan represents 100 units. The other plans contribute in proportion to their
weights. The warning about running out before a reset requires fresh readings for every
enabled account and a usable forecast.

The detailed **Pools**, **Charts**, and **Resets** views below the account list share
a provider filter and a 14-day date range.

**Charts** stacks providers so you can compare forecasts without opening account details.
Select a window on each chart. A model-specific window counts only accounts reporting that
window. A solid line shows recorded capacity. The dashed line estimates future capacity, including
resets. Pick **1h**, **3h**, or **6h** to change the recent usage period. On phones, use
**Chart options**. The displayed burn rate uses the actual sample period, which can expand
to 24 hours when readings are sparse. **Collecting data** means there is no reliable rate yet.
Switch **Remaining** to **Drain rate** to graph usage per hour. The solid line uses the
selected period and excludes refills. The dashed line shows projected use under the scenario
you choose in **Chart options**. To inspect a chart, hover over it or press Tab until the
chart has focus. Use the arrow keys to move between points. Home and End select the first
and last points. Escape hides the readout.

**Pools.** Every provider whose accounts report a quota window that renews gets the same pool
card: a chart of the pooled remaining quota with its projection, the time the pool runs dry (its
tooltip gives the recent burn rate), the next reset, and a row per account. A provider the recorder
samples is charted from its history; any other provider (the recorder is off, or it has not
sampled the provider yet) is charted from each account's latest live read, which the Refresh
button or the card's **Read quota now** takes. Selecting an account's name opens its full read
beneath the row: every window with its reset time, the plan details, Claude extra usage, Codex
banked resets and credit overage, xAI usage breakdown and pay-as-you-go state, Antigravity groups
and their models, the last read's error, and the account's actions (read again, Claude reset
grants, Codex reset quota). A provider whose accounts report no renewing window at all, such as
an API key or an account whose read failed, is listed in the same kind of table below the pools.
A reset less than a minute away shows `<1m`. A positive balance below half a percent shows
`<1%` so it stays distinct from an exhausted window. Disabled accounts and Claude accounts
that require sign-in show **Unavailable** for banked resets. If a quota read fails, open the
account to check when the last successful reading was taken. The panel hides diagnostic text
that appears to contain credentials.

Account emails are shown; **Hide emails** blurs them and the choice is remembered in the browser.

**Resets.** A calendar of every account window: one lane per window, grouped by provider and
ordered the way soonest-reset-first routes (soonest reset of an account's longest window first).
Each bar runs from when a window opened to when it resets; the current one is solid with its
remaining share, upcoming ones are dashed, and elapsed ones are muted and show how much was left
unspent when they reset. 5-hour windows start on first use, so only the current one is drawn.
Monthly windows (the xAI billing month, Mistral budgets) turn over on the calendar month. Banked
resets are marked at their expiry, with **Use reset** beside the account. Above the
calendar, **Next resets** lists the soonest daily-or-longer resets with the allowance still
unspent on each: whatever is left when a window resets is lost. A window filter (5-hour, Weekly,
Monthly) narrows both.

### How to read a forecast

The headline rate is the number of pool percentage points used per hour. For example,
a pool with 40 points left would last four hours at a constant 10 points per hour
if no account refilled. The dashed line also accounts for scheduled refills. The farther
ahead it projects, the more it relies on the average over the last seven days.

The projection spends quota on the account with the earliest reset first. When the panel
has enough paired weekly and five-hour readings, it estimates how much weekly quota
each five-hour allowance can supply. If that allowance runs out, the projection shifts
demand to another account until the short window refills. Actual requests also depend
on model availability, session affinity, and your [routing settings](routing.md).

While **Collecting data** appears, the panel withholds the depletion estimate.
**Future usage** set to **None** can still show scheduled refills. A sudden workload
change or an unexpected early refill can move the estimate after the next poll.

### Early refills and revised deadlines

The panel uses the latest reset time reported for each window. A change to a future
deadline alone does not count as a refill. If a provider postpones the deadline just
as it passes and the counter keeps running, the chart removes the apparent refill.
The panel treats a delay of up to one hour or 2% of the period, whichever is longer,
as a small correction when remaining quota rises by less than five percentage points.

The panel infers an early reset when remaining quota rises by at least five percentage
points and either reaches 90% or the new deadline places the start of a fresh period
between polls. The calendar marks the first reading that shows the refill. The actual
reset may have occurred earlier, between readings. The elapsed bar shows what remained
at the last successful poll before the refill. The next deadline can stay the same,
move, or be unknown. For example, if weekly usage drops from 83% to 3%, the elapsed
bar shows 17% unspent and the forecast counts 3% spent in the new window.

### Idle time and gaps

When a polling interval straddles the start of the selected lookback, the estimate
counts only the overlapping share of usage. A scheduled reset narrows that interval
to the time since the reset. Across a refill, the panel averages measured usage over
the observed time, including idle periods.

An account stops contributing to the rate after an hour without a successful reading
of that window, or three polling intervals if longer. A gap longer than six hours
or three polling intervals, whichever is longer, starts a new run of readings for
the recent rate. The longer-term average can still use measured intervals on either
side of the gap over the last seven days. It excludes both the gap and the change in
usage across it. A single reading after an outage cannot establish a rate. A full
day of unchanged readings can establish a rate of zero.

The panel checks for new history every minute while the page is visible. The hub polls
providers on its own schedule. If a history update fails, the panel keeps the previous
readings and shows a warning in the header. Select **Refresh** to request a new poll.
If one account keeps failing, open its row in **Pools** to check the latest error.

### Banked resets

Some providers give an account resets to use early. The Overview reads them when it opens and on
Refresh, and **Use reset** asks before spending one, which cannot be undone.

| Provider | What it lists |
| --- | --- |
| Codex | Reset credits |
| Claude | Reset grants; the dialog says what each kind refills |
| Grok | SuperGrok reset tokens. None is spent while the week is unused |
| Antigravity | Banked quota resets, with the reason when Google does not allow one yet |

Claude and Codex always have a **Banked resets** column. For Grok and Antigravity, **Use reset**
appears under an account's name only while it holds one. Other providers offer no banked resets
the hub can read.

Providers the hub reads with an API key rather than a credential file, such as a Mistral EDU key
with monthly budgets, exist only in the history; they get a tab, a pool and calendar lanes all the
same. Open an account to see the money behind a budget ("$0.39 of $15 spent").

Mistral's API usage and Vibe Code are separate limits, so each gets its own row, capacity and
reset, like two accounts of one pool. The larger budget counts as 100% and the other by its money:
$15 beside $150 is 10%, and the pool reads "of 110%". Open a row to see its spending. Limits that
state no amount, or use different currencies, weigh the same. The tab and the card still count one
account.

Pooled figures are in percent of the heaviest plan in the pool. That plan's account counts as
100% and a lighter plan by its [plan weight](routing.md#plan-capacity): a Max 5x and a Pro
account pool to 120% (Max 5x = 100%, Pro = 20%), so 38% left on the Max 5x and none on the Pro
reads as "38% of 120%". A pool whose accounts all weigh the same reads as N × 100%. The chart
axis, reset steps, burn rate and the accounts' Capacity column use the same unit. Plan weights
are edited from the sliders button on each pool card.

## Turn it on

```yaml
quota-history:
  enabled: true
  interval: 10m
  retention: 35d
  path: ""
  providers: []
```

| Key | Meaning | Default |
| --- | --- | --- |
| `enabled` | Run the recorder. When `false`, nothing is polled or written. | `false` |
| `interval` | Time between polls of each account. Go duration or `<n>d`. Minimum `5m`. | `10m` |
| `retention` | Samples older than this are deleted, checked hourly. Minimum `1d`. | `35d` |
| `providers` | Provider IDs to poll, for example `[claude, codex, kimi, mistral]`. An omitted or empty list enables every supported provider, including registered quota plugins. | `[]` |
| `path` | Database file. Relative paths resolve against the config file's directory. | `quota-history.db` next to the config file |

The installer enables the recorder for all supported providers. If you omit the
`quota-history` section, the recorder stays off. Changes apply on config reload without a restart.
Keep the database outside the auth directory. The recorder rejects a path inside it.

## What it reads

Enabling quota history means the hub polls each selected provider's usage endpoint on the
configured interval. Disabled accounts are included in the account list and skipped during polling.
One account's reading is given at most 45 seconds; an account that does not answer in time is
recorded as an error for that round and the next account is read. Antigravity reports
`token refresh due` until the hub renews the account. For xAI, the recorder can use a
still-valid access token during the renewal window. If it has expired, the recorder and
panel share the hub's credential manager to renew it and respect scheduled retries.

When Claude reports an expired access token on a usage or profile read, the hub can renew it
through the same credential manager that handles model requests and retry the read once.
If Anthropic rejects the refresh grant, Overview shows **Sign in soon** while the existing
access token works. Once access expires, the recorder skips upstream reads and the account
stops contributing to available capacity. Expand its row and select **Sign in again** with
the same Claude account on this hub. The next successful reading restores the quota display.

When a provider leaves `providers`, or the recorder is turned off, the readings it took for those
accounts are dropped from routing straight away.
Each request uses the account's credentials and configured proxy through the existing management
transport. Registered quota plugins use the host's per-account quota capability and HTTP client.

| Provider | Usage endpoint | Window keys |
| --- | --- | --- |
| Claude | `GET https://api.anthropic.com/api/oauth/usage` | `five_hour`, `seven_day`, `seven_day_opus`, `seven_day_fable` |
| Codex | `GET https://chatgpt.com/backend-api/wham/usage` | `five_hour`, `seven_day` |
| xAI/Grok (`xai`) | `GET https://cli-chat-proxy.grok.com/v1/billing?format=credits` and `GET https://cli-chat-proxy.grok.com/v1/billing` | `weekly`, `monthly` |
| Antigravity (`antigravity`) | `POST /v1internal:retrieveUserQuotaSummary` on the three hosts below, with `{"project":"<account project ID>"}` | `group_<group>_<bucket>`, such as `group_gemini_models_gemini_weekly` |
| Kimi (`kimi`, `kimi-ai`) | `GET https://api.kimi.com/coding/v1/usages` or `https://api.kimi.ai/coding/v1/usages`, following the credential's domain | `summary`, `monthly`, `limit_<name>` or `limit_<hours>h` |
| Meta/Muse (`meta`) | `POST https://api.meta.ai/muse-code/key` with `{}` and the account's DCA token | `window`, `weekly` |
| Devin (`devin`) | `POST https://server.codeium.com/exa.seat_management_pb.SeatManagementService/GetUserStatus` with the panel's Connect JSON metadata | `daily`, `weekly` |
| Qoder (`qoder`) | `GET https://api.qoder.sh/sash/api/v2/me/usage`, with `GET https://api.qoder.sh/api/v2/quota/usage` as a fallback | `monthly`, `add_on` |
| Mistral (`mistral`) | `GET https://api.mistral.ai/v1/billing/budget` with the upstream API key | `api_monthly`, `vibe_monthly` |
| Registered quota plugins | The existing plugin host `FetchQuota` capability selects the upstream endpoint | `group_<group>_<window>` |

Antigravity tries `daily-cloudcode-pa.googleapis.com`,
`daily-cloudcode-pa.sandbox.googleapis.com`, then `cloudcode-pa.googleapis.com`. It preserves
partial pools across responses and stops when Gemini quota is available, following the panel.
The account must have a project ID. Claude also reads its OAuth profile at most every six hours
for the cached plan label.

Qoder uses the personal access token in its auth file to obtain a short-lived session
token. The plan credits renew at the reported refresh time. Add-on credits do not renew.
The hub displays these balances in Overview and does not route requests to Qoder.

Mistral API-key upstreams are recognized by the `api.mistral.ai` base URL host. The configured
upstream name labels the history account. `GET /v1/billing/subscription` supplies `plan_name`,
cached for six hours. The `api_monthly` window is labeled "API usage" and `vibe_monthly` is
labeled "Vibe Code". Each records `usage_percentage` as `used_percent`, `reset_at` as `resets_at`,
and the current UTC calendar month's length as `period_hours` (672, 696, 720 or 744 hours).
Resets occur on the first day of each month, UTC. Percentages above 100 are preserved so spending
can be calculated accurately. Missing budget objects are skipped, and a response with neither
budget records an empty-payload error. A missing reset is stored as `null`.

Each sample stores used percentage, reset time and period in hours. Existing Claude/Codex
window keys and the history response shape are preserved. Group and bucket names are normalized
to lowercase with underscore separators. A missing bucket ID uses its window name, then its
array index. Kimi limit keys use the name/title/scope when available, then the explicit period,
then the array index. Duplicate keys gain an index suffix. These index fallbacks follow the
provider's response order. An unknown period is stored as `0` and an absent reset as `null`.
The recorder skips windows with unknown usage by default. When Codex reports a limit
hit without a percentage, the recorder can display that window as 100% used.
This estimate does not rank accounts.
xAI serializes proto3 JSON, which omits `creditUsagePercent` at 0%; the recorder stores `0`
only when the field is absent on a dated weekly or monthly period with an empty `productUsage`,
while an explicit `null`, an invalid value or a partial product breakdown stays unknown.

Soonest-reset-first routing ranks accounts by the longest renewing window that governs
the requested model. Model-scoped windows take precedence over account-wide windows of equal
length. A spent shorter window can also rule out an account. See the
[routing rules](routing.md#soonest-reset-first) for unread accounts, cooldowns, and ties.
Claude also reports model-specific weekly limits.
Antigravity bucket IDs identify Gemini, Claude and GPT pools, including model-specific prefixes.
Unidentified Antigravity pools remain in history and contribute no routing rank. Plugin groups
with recognized model pools use those scopes. Other plugin groups apply account-wide because
the current plugin quota contract supplies no model-scope field. Renewing plugin windows need
a known period (`5h`, `weekly`, `daily`, or a duration such as `24h` or `7d`).

A usable reading requires a known used percentage, positive period and future reset. Providers
without such a reading retain their existing routing behavior. xAI paid-account health checks
supply no quota window, so the recorder uses billing data and leaves accounts without it
unranked. Billing periods need both start and end times to establish their duration. Kimi's
weekly summary and monthly summary use the same 7-day and 30-day periods as the panel.
Providers without a built-in usage call or registered quota capability, including standalone
Gemini CLI and declarative plugin probes, are skipped. Passive response-header parsing remains
limited to the existing supported headers.

A failed poll is stored as a sample with an `error` message, so gaps in the chart have a reason.
The recorder's management transport rejects provider replies larger than 2 MiB.
A truncated Claude or Codex document fails the poll. In a complete document, the recorder
keeps usable windows and skips invalid counters. If no usable window remains, the sample
contains an error. A damaged database row with a missing counter or mismatched account
or timestamp is skipped on read.

Mistral's API and Vibe Code allowances cover separate request types. The recorder keeps both as
usage-only windows with account weight 1. Routing continues to use ordinary account selection
and upstream failure handling for these accounts.

## API

Use `/v8/management` for new clients. The legacy `/v0/management` endpoints omit the
incremental digest and account renewal state. Both versions require a management secret.

The examples use Bash on the hub machine and the installer's loopback address.
Read the secret without echoing it or including it in your shell history.

```bash
read -rs -p 'Management secret: ' management_secret
printf '\n'
```

### Read history

```bash
printf 'Authorization: Bearer %s\n' "$management_secret" | \
  curl -fsS -H @- http://127.0.0.1:8317/v8/management/quota-history
```

`since` and `until` are inclusive Unix times in milliseconds. `until` defaults to now and
`since` to 14 days before `until`. This example shows one successful reading.

```json
{
  "enabled": true,
  "interval_seconds": 600,
  "now": 1763164800000,
  "accounts": [
    { "auth_index": "<id>", "provider": "claude", "label": "<label>", "plan": "max", "weight": 5, "disabled": false }
  ],
  "samples": [
    {
      "t": 1763164200000,
      "auth_index": "<id>",
      "windows": {
        "five_hour": { "used_percent": 42, "resets_at": 1763172000000, "period_hours": 5 },
        "seven_day": { "used_percent": 61, "resets_at": 1763510400000, "period_hours": 168 }
      },
      "error": ""
    }
  ]
}
```

Windows can also include `label`, `budget` and `currency`. `budget` is the monetary allowance
from `initial_budget`, such as `15`, and `currency` is its currency code, such as `"USD"`.
Empty values are omitted. Spending is `budget * used_percent / 100`. A Mistral API window
can therefore be returned as follows.

```json
{
  "used_percent": 2.59892596,
  "resets_at": 1796083200000,
  "period_hours": 720,
  "label": "API usage",
  "budget": 15,
  "currency": "USD"
}
```

An enabled recorder can return an empty `samples` array before the first poll or when the
range contains no readings. When the recorder is off, the response is `200` with
`"enabled": false` and empty arrays. Invalid timestamps or an inverted range return `400`.
A database read failure returns `500`.

For incremental reads under `/v8/management`, set `since` to your newest `t` and `window`
to the start of the displayed range. The response can include a digest like this one.

```json
{ "window": { "samples": 2, "hash": 4227503994 } }
```

The digest covers sample keys from `window` to `until`. `hash` is the 32-bit FNV-1a hash of
`<t><auth_index>` and a newline for each, in time order. Replace what you hold from `since` on with
the returned samples and drop those before `window`. If count and hash do not match the result, or
`window` is missing, read the whole range. It is missing when a full read would be thinned out,
which happens above 2000 samples for one account. The Overview polls this way.
When thinning a response, the hub keeps a regularly spaced series and the newest reading.
It reserves up to half the per-account limit for pairs of readings around counter decreases
and scheduled resets, favoring recent events. The stored samples stay unchanged.

### Poll now

```bash
printf 'Authorization: Bearer %s\n' "$management_secret" | \
  curl -fsS -H @- -X POST http://127.0.0.1:8317/v8/management/quota-history/refresh
```

**Refresh** starts a poll of enabled accounts for the selected providers. Concurrent
refreshes share one poll. A response such as `{"samples": 4, "done": true}` counts all
stored samples, including failed readings. After 60 seconds the endpoint returns
`"done": false` if the poll is still running. Read history again to see later results.
The endpoint returns `409` when the recorder is disabled. Run `unset management_secret`
when you finish.
