// The two ways a command reaches a sandbox: Luxor's own SDK, and Sandbox
// SDK, one adapter for E2B, Daytona and local Docker. Each takes a spec and
// answers { exitCode, stdout, stderr, timedOut, files, fileErrors }; the
// SDKs are imported only when used, and tests hand in fakes.

export const LUXOR = "luxor"
export const SDK_PROVIDERS = ["e2b", "daytona", "docker"]
export const PROVIDERS = [LUXOR, ...SDK_PROVIDERS]

// What each provider needs, for `status` and for errors.
export const INFO = {
  luxor: { label: "Luxor", credential: "LUXOR_API_KEY", docs: "https://luxor.ai/docs/sandbox/cli" },
  e2b: { label: "E2B", credential: "E2B_API_KEY", docs: "https://e2b.dev" },
  daytona: { label: "Daytona", credential: "DAYTONA_API_KEY", docs: "https://daytona.io" },
  docker: { label: "local Docker", credential: undefined, docs: "https://docs.docker.com/get-started/get-docker/" },
}

// A provider's credential: the plugin's options first, then the environment.
export function credential(provider, options = {}, env = process.env) {
  const name = INFO[provider]?.credential
  if (!name) return undefined
  if (provider === LUXOR) {
    return (
      options.luxorApiKey?.trim() ||
      env.LUXOR_AUTH_TOKEN?.trim() ||
      env.LUXOR_API_KEY?.trim() ||
      env.TENKI_AUTH_TOKEN?.trim() ||
      env.TENKI_API_KEY?.trim() ||
      undefined
    )
  }
  return options[`${provider}ApiKey`]?.trim() || env[name]?.trim() || undefined
}

export function configured(provider, options = {}, env = process.env) {
  return INFO[provider]?.credential === undefined || Boolean(credential(provider, options, env))
}

const decoder = new TextDecoder()
const text = (v) => (v instanceof Uint8Array ? decoder.decode(v) : typeof v === "string" ? v : "")

export function shellQuote(value) {
  return `'${String(value).replaceAll("'", `'\\''`)}'`
}

// Luxor: create, run under sh -lc, read the requested files while the
// session is alive, close. Its guest user owns /home/tenki.
export async function runLuxor(spec, { factory = luxorFactory } = {}) {
  const auth = spec.auth
  if (!auth) {
    throw new Error(`No Luxor key: set the plugin's luxorApiKey option or LUXOR_API_KEY (an lx_… key from luxor.ai). ${INFO.luxor.docs}`)
  }
  const session = await factory({ authToken: auth, maxDurationMs: spec.timeoutSeconds * 1000 + 60_000 })
  const files = {}
  const fileErrors = {}
  try {
    const result = await session.run(["sh", "-lc", spec.command])
    for (const path of spec.fetch ?? []) {
      try {
        files[path] = text(await session.readFile(path))
      } catch (err) {
        fileErrors[path] = err instanceof Error ? err.message : String(err)
      }
    }
    return { exitCode: result.exitCode, stdout: text(result.stdout), stderr: text(result.stderr), timedOut: false, files, fileErrors }
  } finally {
    await session.close().catch(() => {})
  }
}

async function luxorFactory({ authToken, maxDurationMs }) {
  const { LuxorSandbox } = await import("@tenkicloud/sandbox")
  const client = new LuxorSandbox({ authToken })
  const session = await client.create({ cpuCores: 2, memoryMb: 4096, maxDurationMs, allowOutbound: true })
  return {
    run: async (argv) => {
      const r = await session.run(argv)
      return { exitCode: r.exitCode, stdout: r.stdout, stderr: r.stderr }
    },
    readFile: (path) => session.readFile(path),
    close: () => session.close(),
  }
}

// Sandbox SDK: create with a hard lifetime so an orphan expires by itself,
// run under sh -lc, read the files, destroy.
export async function runSdk(spec, { load = loadSdkProvider, sdk } = {}) {
  const provider = await load(spec.provider)
  const { createSandbox, SandboxError } = sdk ?? (await import("@opencoredev/sandbox-sdk"))
  const timeoutMs = spec.timeoutSeconds * 1000
  const base = { labels: { app: "magpie-sandbox" } }
  let box
  try {
    box = await createSandbox(provider, { ...base, timeoutMs: timeoutMs + 5 * 60_000 })
  } catch (err) {
    if (SandboxError && err instanceof SandboxError && err.code === "unsupported") {
      box = await createSandbox(provider, base)
    } else {
      throw err
    }
  }
  const files = {}
  const fileErrors = {}
  try {
    const result = await box.run(`sh -lc ${shellQuote(spec.command)}`, { timeoutMs })
    for (const path of spec.fetch ?? []) {
      try {
        files[path] = text(await box.files.read(path, { as: "bytes" }))
      } catch (err) {
        fileErrors[path] = err instanceof Error ? err.message : String(err)
      }
    }
    return {
      exitCode: result.exitCode ?? 124,
      stdout: result.stdout ?? "",
      stderr: result.timedOut ? `${result.stderr ?? ""}\ncommand timed out after ${spec.timeoutSeconds}s\n` : result.stderr ?? "",
      timedOut: Boolean(result.timedOut),
      files,
      fileErrors,
    }
  } finally {
    await box.destroy().catch(() => {})
  }
}

// The SDK reads only DOCKER_HOST and otherwise assumes /var/run/docker.sock,
// which is wrong for Colima, OrbStack and any non-default context, so ask the
// docker CLI which socket the selected context uses. Undefined means "leave
// it to the SDK" (DOCKER_HOST set, no CLI, or not a unix socket).
export async function activeDockerHost(env = process.env, exec) {
  if (env.DOCKER_HOST?.trim()) return undefined
  try {
    const run =
      exec ??
      (async () => {
        const { execFile } = await import("node:child_process")
        const { promisify } = await import("node:util")
        return (await promisify(execFile)("docker", ["context", "inspect", "--format", "{{.Endpoints.docker.Host}}"], { timeout: 5000 })).stdout
      })
    const host = String(await run()).trim()
    return host.startsWith("unix:///") ? host : undefined
  } catch {
    return undefined
  }
}

async function loadSdkProvider(name) {
  switch (name) {
    case "e2b":
      return (await import("@opencoredev/sandbox-sdk/e2b")).e2b()
    case "daytona":
      return (await import("@opencoredev/sandbox-sdk/daytona")).daytona()
    case "docker":
    {
      const dockerHost = await activeDockerHost()
      return (await import("@opencoredev/sandbox-sdk/local")).local(dockerHost ? { dockerHost } : {})
    }
    default:
      throw new Error(`Unknown sandbox provider "${name}". Expected one of ${PROVIDERS.join(", ")}.`)
  }
}

export async function runInSandbox(spec, deps = {}) {
  if (spec.provider === LUXOR) return runLuxor(spec, deps.luxor)
  if (SDK_PROVIDERS.includes(spec.provider)) return runSdk(spec, deps.sdk)
  throw new Error(`Unknown sandbox provider "${spec.provider}". Expected one of ${PROVIDERS.join(", ")}.`)
}
