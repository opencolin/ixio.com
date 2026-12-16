# tools-sandbox

Gives every agent Magpie serves two tools:

- `sandbox_run`: run a shell command in a fresh, disposable cloud sandbox and get back its exit code, stdout, stderr and any files you ask for. The sandbox is empty, has network access and is deleted when the command ends.
- `sandbox_status`: which providers are set up, and the default.

Providers: `luxor` (default; `tenki` is an alias), `e2b`, `daytona`, `docker` (local, through Sandbox SDK).

## Setup

Nothing to install: this plugin comes with Ixio and is on the plugin list from the first start. Turn it off or remove it like any plugin (`ixio plugin off sandbox`, `ixio plugin rm sandbox`); once removed it stays removed, and `ixio plugin add <this folder>` brings it back.

Give it a key, either in your shell before starting Ixio:

```
export LUXOR_API_KEY=lx_...
```

or as a plugin option (stored as plain JSON in Ixio's plugin settings):

```
ixio plugin options sandbox '{"provider":"luxor","luxorApiKey":"lx_..."}'
```

Keys can also come from `E2B_API_KEY` and `DAYTONA_API_KEY`. Local Docker needs no key: set `{"provider":"docker"}`.

## Limits

- A tool call is bounded by Magpie (its docs say between 55 seconds and 10 minutes), so a command defaults to 5 minutes and is capped at 9.
- This runs one command per sandbox. It does not run an agent inside the sandbox or keep a sandbox between calls; that needs more than a plugin can do (no terminal passthrough) and is not built.
- Not yet run inside Magpie against a live key. Tests use fake backends: `bun test`.
