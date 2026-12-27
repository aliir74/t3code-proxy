# CLIProxyAPI review for v0.2.x

The first t3code-proxy commit imported [CLIProxyAPI v8.0.72](https://github.com/router-for-me/CLIProxyAPI/releases/tag/v8.0.72)
into a separate Git history. GitHub's comparison counts every upstream commit, including the
4,875 commits through the imported version.

On December 27, 2026, upstream [main at 3fd0027](https://github.com/router-for-me/CLIProxyAPI/commit/3fd0027da3ff6dd85e2f8d9e5d07a7c0e0908789)
had 5,767 commits. The review covered the 892 subsequent commits, including 51 merges.
We screened commit summaries by subsystem, compared selected high-impact patches to the
local code, and tested the fixes with simulated providers. This review cannot establish
that every upstream change is covered. Home mode, plugin lifecycle, scheduler behavior,
and some streaming paths still differ. A working local test cannot establish provider approval.

## Findings

| Area | Upstream commits | Result in v0.2.0 |
| --- | --- | --- |
| Codex refresh | `38397e40c`, `0a553ae08` | Wait for remote storage to commit a renewal. Retry a failed object storage capability check. |
| Credential files | `883470523`, `92eac95a2` | Replace files atomically and preserve symbolic links during updates and rollback. |
| Sign-in callbacks | `518b5cfe3`, `b3849b339` | Reuse the issued client ID on reauthorization and distinguish concurrent callback flows. |
| Configuration | `1197f549b` | Preserve explicit false overrides on save. |
| Account lifecycle | `235d00d13`, `987252cfc`, `e171b9ec8`, `0a34244e3` | Synchronize shared metadata, honor account holds, skip unavailable renewals, and check for canceled or replaced accounts. |
| Antigravity | `720de54a1`, `5cbb1255c`, `81018ba47`, `d88d8dcb5` | Stop on provider suspensions during discovery, generation, streaming, token counts, and credit checks. |
| Meta | `db276e8b1`, `27e298cff` | Preserve terminal output and report cut-off streams. |
| Existing behavior | `99a1c1caa`, `1256eef2e`, `44c9b4e06` | Local changes already addressed stalled refresh work, Claude rate-limit headers, and Gemini stream errors. |

Both published upstream advisories reviewed,
[GHSA-4w5v-m7vx-jpmh](https://github.com/router-for-me/CLIProxyAPI/security/advisories/GHSA-4w5v-m7vx-jpmh)
and [GHSA-j4xx-x47j-7h54](https://github.com/router-for-me/CLIProxyAPI/security/advisories/GHSA-j4xx-x47j-7h54),
list 8.0.45 as patched. The imported version is later. Local regression tests cover bounded
request log decompression and incomplete request bodies.

## Follow-up in v0.2.1

A second pass compared production Go patches after normalizing the module path. A matching
patch indicates shared code. A patch that still applies can also have an equivalent local
implementation elsewhere. We reproduced three additional failures with regression tests
before adapting the upstream fixes.

| Upstream change | Regression test |
| --- | --- |
| [Preserve concurrent credential state](https://github.com/router-for-me/CLIProxyAPI/commit/fb522bb3ec29feb7c39fcfdf8376717a57c53920) | [Metadata saves](../sdk/cliproxy/auth/conductor_metadata_state_test.go) |
| [Keep removed accounts out of Home sessions](https://github.com/router-for-me/CLIProxyAPI/commit/6902810ac5d743bdb3113619910f85e920db5634) | [Home account removal](../sdk/cliproxy/auth/conductor_home_remove_owner_test.go) |
| [Release the registry lock before token counting](https://github.com/router-for-me/CLIProxyAPI/commit/2d1c17cc69f858cc298f47b81c6180ebe40c351b) | [Token-count callbacks](../sdk/translator/token_count_callback_test.go) |

## Reproduce the comparison

Run these commands in the repository. The fetch leaves local release tags alone.

```sh
git fetch --no-tags https://github.com/router-for-me/CLIProxyAPI.git main
base=e96d4c4818851cf0e96d27b2bc8b67379e449d9e
tip=3fd0027da3ff6dd85e2f8d9e5d07a7c0e0908789
git rev-list --count "$base"
git rev-list --count "$tip"
git rev-list --count "$base..$tip"
git rev-list --count --merges "$base..$tip"
git log --no-merges --oneline "$base..$tip"
make verify
```
