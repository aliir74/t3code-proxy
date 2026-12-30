<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/brand/banner-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="assets/brand/banner-light.svg">
    <img alt="t3code-proxy" src="assets/brand/banner-light.svg" width="374">
  </picture>
</p>

<p align="center">
  <a href="https://github.com/rune-gh/t3code-proxy/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/rune-gh/t3code-proxy/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/rune-gh/t3code-proxy/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/rune-gh/t3code-proxy"></a>
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-blue.svg"></a>
</p>

<p align="center">
  <strong>t3code-proxy is a self-hosted proxy for T3 Code.</strong><br>
  Manage multiple accounts from the same provider on one machine.<br>
  See how much quota is left, when it resets, and how long it could last at your current pace.
</p>

<p align="center">
  <a href="#try-the-panel-with-sample-data">Try&nbsp;the&nbsp;demo</a>&nbsp;·
  <a href="#install-the-hub">Install</a>&nbsp;·
  <a href="docs/t3code.md">Connect&nbsp;T3&nbsp;Code</a>&nbsp;·
  <a href="https://github.com/rune-gh/t3code-proxy/issues/new?template=feedback.yml">Give&nbsp;feedback</a>&nbsp;·
  <a href="CONTRIBUTING.md">Contribute</a>&nbsp;·
  <a href="#contributors">Contributors</a>
</p>

<p align="center">
  <img src="docs/assets/overview.png" alt="Overview charts with sample Claude and Codex accounts. Solid lines show recorded quota and dashed lines show forecasts.">
</p>

<p align="center">
  <em>Sample data. Each account on the largest plan counts as 100%. Smaller plans contribute
  in proportion to their configured weight. A pool of three equal accounts holds 300%.</em>
</p>

## How it works with T3 Code

Configure the client on each machine where T3 Code runs agents. The client sends requests to
one hub URL. Your provider credentials stay on the hub. For remote machines, use a private
network such as Tailscale.

- **Route new conversations.** If two eligible accounts reset on Tuesday and Friday, the
  installer's hub configuration prefers Tuesday's account. [Session affinity](docs/routing.md)
  keeps later turns on the same account while it remains eligible and the binding is active.
- **Compare providers.** On **Overview**, select a provider to see its accounts and next resets.
  In **Activity**, select a 10-minute bar to see requests and failures by provider for that interval.
- **Check your pace.** In **Overview → Charts**, switch between remaining quota and hourly
  drain. Compare short and weekly windows. Use **Resets** to see the next refill per account.
  [Forecasts](docs/quota-history.md#how-to-read-a-forecast) use recent readings and up to
  seven days of history. **Collecting data** means the panel needs more readings.
- **See limits in T3 Code.** Add the hub as a [usage provider](docs/t3code.md#add-the-hub-as-a-usage-provider)
  to see supported accounts under **Usage → Limits**. This is separate from routing requests.

The hub also works with standalone clients and OpenAI-compatible endpoints.
[Check which providers report quota and support ranked routing](docs/providers.md#capability-table).

## Try the panel with sample data

You need [Bun](https://bun.sh/). This demo uses synthetic accounts and requires no hub,
provider keys, or subscriptions.

```sh
git clone https://github.com/rune-gh/t3code-proxy.git
cd t3code-proxy/web
bun install --frozen-lockfile
bun run dev --host 127.0.0.1 --port 5173 --strictPort
```

Open the [sample dashboard](http://127.0.0.1:5173/?fixture=quota-history#/quota).
Select **Charts**, then compare the **1h** and **6h** estimates. Choose **Chart options**
to see how the forecast changes if usage doubles. Tab to a chart and use the arrow keys to
inspect individual readings. Try the [live-only demo](http://127.0.0.1:5173/?fixture=quota-history&history=off#/quota)
to see the panel without recorded history.

## Install the hub

> [!IMPORTANT]
> Use credentials your provider permits you to use through a proxy. Prefer official API keys.
> Subscription proxying can violate provider terms and lead to suspension. Never share accounts,
> resell access, or switch accounts to bypass usage limits. Read the
> [provider rules](docs/provider-terms.md) before connecting a real account.

[Download a release](https://github.com/rune-gh/t3code-proxy/releases/latest) for Linux,
macOS, or Windows on x64 or ARM64. Each archive includes the Go binary and the embedded web panel.
You can also [build from source](docs/setup.md#from-source) or [use Docker](docs/setup.md#docker).

For a first install on Linux or macOS, download and inspect the installer, then run it.

```sh
curl -fsSL https://raw.githubusercontent.com/rune-gh/t3code-proxy/main/scripts/install.sh -o install.sh
less install.sh
sh install.sh --no-service
```

1. Open `~/.local/share/t3code-proxy/config.yaml` privately. Save the management secret before
   first start. The hub hashes it on startup. The separate client key is under `access.api-keys`.
2. Start the hub with `~/.local/bin/t3code-proxy -config ~/.local/share/t3code-proxy/config.yaml`.
   Check [local health](http://127.0.0.1:8317/healthz) and open the [panel](http://127.0.0.1:8317/management.html).
3. [Connect a provider](docs/setup.md#5-connect-a-provider). Open **Connect** in the panel
   for client settings. For Codex in T3 Code, select **Use existing CLI** on the machine
   that runs the thread.

The installer enables [quota history](docs/quota-history.md#turn-it-on) and
[soonest-reset-first routing](docs/routing.md#soonest-reset-first). If you write your own
config and omit those settings, the recorder stays off and the hub uses round-robin.

Keep the panel private. The management secret grants administrative access.
See the [setup guide](docs/setup.md) for Windows, background services, and remote access.

## Contributors

<p>
  <a href="https://github.com/rune-gh"><img src="https://avatars.githubusercontent.com/u/157205701?s=96&amp;v=4" width="44" height="44" align="middle" alt=""> <strong>@rune-gh</strong></a>
  maintains t3code-proxy. <a href="https://github.com/rune-gh/t3code-proxy/graphs/contributors">View all contributions</a>
</p>

### Help improve the project

Try the sample panel on a phone, test a reset forecast with synthetic readings, or check a
[T3 Code setup step](docs/t3code.md) on your OS. We welcome small documentation fixes and tests.

[Send feedback](https://github.com/rune-gh/t3code-proxy/issues/new?template=feedback.yml) ·
[Report a bug](https://github.com/rune-gh/t3code-proxy/issues/new?template=bug_report.yml) ·
[Suggest a feature](https://github.com/rune-gh/t3code-proxy/issues/new?template=feature_request.yml) ·
[Development guide](docs/development.md) · [Code of conduct](CODE_OF_CONDUCT.md)

Keep credentials and private logs out of public issues. [Report security problems privately](SECURITY.md).

## Project and license

This independent project builds on [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI)
and [CLI Proxy API Management Center](https://github.com/router-for-me/Cli-Proxy-API-Management-Center).
Theo Browne's [multi-machine setup](https://x.com/theo/status/2114670780403560717) and
[quota charts](https://x.com/theo/status/2135171251631165842/photo/1) inspired the workflow.
T3, Theo Browne, and the model providers have no affiliation with this project.

[MIT license](LICENSE) · [Attribution and data sources](NOTICE) ·
[Documentation](docs/README.md) · [Changelog](CHANGELOG.md)
