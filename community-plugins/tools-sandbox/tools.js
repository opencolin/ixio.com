// The sandbox tools themselves, kept out of index.js: Magpie calls every
// export of a plugin module as a plugin, so index.js exports only the plugin.
// Tools that give every agent a disposable cloud machine. Magpie serves them
// as `sandbox_run` and `sandbox_status` (plugin tools are named
// <plugin>_<tool>, with the tools- prefix dropped).
//
// Options (magpie plugin options sandbox '{"provider":"luxor",...}'):
//   provider     luxor (default), e2b, daytona or docker
//   luxorApiKey, e2bApiKey, daytonaApiKey   each also read from LUXOR_API_KEY,
//                E2B_API_KEY, DAYTONA_API_KEY in the environment
import { INFO, PROVIDERS, configured, credential, runInSandbox } from "./backends.js"

// Magpie bounds a tool call (docs differ on how long: 55 s to 10 min), so a
// command gets 5 minutes unless the agent asks for less or more, up to 9.
const DEFAULT_TIMEOUT = 300
const MAX_TIMEOUT = 540
// What goes back to the agent: the end of a long output is what it needs.
const MAX_OUTPUT = 20_000
const MAX_FILE = 100_000

export const tail = (s, max = MAX_OUTPUT) =>
  s.length <= max ? s : `[…${s.length - max} characters cut]\n${s.slice(s.length - max)}`

const head = (s, max = MAX_FILE) => (s.length <= max ? s : `${s.slice(0, max)}\n[…${s.length - max} characters cut]`)

export function providerOf(args, options = {}) {
  const p = String(args.provider ?? options.provider ?? "luxor").trim().toLowerCase()
  return p === "tenki" ? "luxor" : p
}

export function clampTimeout(value) {
  const n = Number(value)
  if (!Number.isFinite(n) || n <= 0) return DEFAULT_TIMEOUT
  return Math.min(Math.floor(n), MAX_TIMEOUT)
}

export function makeTools(options = {}, deps = {}, env = process.env) {
  return {
    run: {
      description:
        "Run a shell command in a fresh, disposable cloud sandbox and return its exit code, stdout and stderr. " +
        "Use it for installers, unreviewed scripts, destructive or long-running commands that should not touch this computer. " +
        "The sandbox has network access, is empty (nothing from this computer is in it) and is deleted when the command ends.",
      args: {
        type: "object",
        properties: {
          command: { type: "string", description: "The shell command to run (sh -lc)." },
          provider: { type: "string", enum: PROVIDERS, description: "Where to run it. Default: the plugin's provider option, else luxor." },
          timeout_seconds: { type: "number", description: `Give up after this long. Default ${DEFAULT_TIMEOUT}, at most ${MAX_TIMEOUT}.` },
          fetch: { type: "array", items: { type: "string" }, description: "Paths of text files to read out of the sandbox after the command." },
        },
        required: ["command"],
      },
      execute: async (args) => {
        const command = typeof args.command === "string" ? args.command.trim() : ""
        if (!command) throw new Error("command is empty")
        const provider = providerOf(args, options)
        if (!PROVIDERS.includes(provider)) {
          throw new Error(`Unknown sandbox provider "${provider}". Expected one of ${PROVIDERS.join(", ")}.`)
        }
        if (!configured(provider, options, env)) {
          throw new Error(`${INFO[provider].label} has no key: set ${INFO[provider].credential} (or the plugin's ${provider}ApiKey option). ${INFO[provider].docs}`)
        }
        const r = await runInSandbox(
          {
            provider,
            command,
            timeoutSeconds: clampTimeout(args.timeout_seconds),
            fetch: Array.isArray(args.fetch) ? args.fetch.map(String) : [],
            auth: credential(provider, options, env),
          },
          deps,
        )
        const files = Object.fromEntries(Object.entries(r.files).map(([k, v]) => [k, head(v)]))
        return {
          provider,
          exitCode: r.exitCode,
          timedOut: r.timedOut,
          stdout: tail(r.stdout),
          stderr: tail(r.stderr),
          ...(Object.keys(files).length ? { files } : {}),
          ...(Object.keys(r.fileErrors).length ? { fileErrors: r.fileErrors } : {}),
        }
      },
    },
    status: {
      description: "Say which sandbox providers are set up (have a key) and which one `run` uses by default.",
      args: { type: "object", properties: {} },
      execute: async () => ({
        default: providerOf({}, options),
        providers: Object.fromEntries(
          PROVIDERS.map((p) => [p, { name: INFO[p].label, ready: configured(p, options, env), needs: INFO[p].credential ?? "Docker running locally" }]),
        ),
      }),
    },
  }
}

