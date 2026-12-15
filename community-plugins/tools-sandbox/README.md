# tools-sandbox

Gives every agent Magpie serves two tools:

- `sandbox_run`: run a shell command in a fresh, disposable cloud sandbox and get back its exit code, stdout, stderr and any files you ask for. The sandbox is empty, has network access and is deleted when the command ends.
- `sandbox_status`: which providers are set up, and the default.

Providers: `luxor` (default; `tenki` is an alias), `e2b`, `daytona`, `docker` (local, through Sandbox SDK).

## Setup

```
magpie plugin add ./community-plugins/tools-sandbox
magpie plugin options sandbox '{"provider":"luxor","luxorApiKey":"lx_..."}'
```

Keys can also come from `LUXOR_API_KEY`, `E2B_API_KEY` and `DAYTONA_API_KEY` in the environment. Options are stored as plain JSON in Magpie's plugin settings.

## Limits

- A tool call is bounded by Magpie (its docs say between 55 seconds and 10 minutes), so a command defaults to 5 minutes and is capped at 9.
- This runs one command per sandbox. It does not run an agent inside the sandbox or keep a sandbox between calls; that needs more than a plugin can do (no terminal passthrough) and is not built.
- Not yet run inside Magpie against a live key. Tests use fake backends: `bun test`.
