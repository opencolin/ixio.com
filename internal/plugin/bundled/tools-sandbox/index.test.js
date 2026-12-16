import { describe, expect, test } from "bun:test"
import { clampTimeout, makeTools, providerOf, tail } from "./tools.js"
import { activeDockerHost, credential, configured, runLuxor, runSdk, shellQuote } from "./backends.js"

const enc = (s) => new TextEncoder().encode(s)

function fakeLuxor(log, { exitCode = 0, stdout = "hi\n", stderr = "", files = {} } = {}) {
  return {
    luxor: {
      factory: async (opts) => {
        log.push(["create", opts])
        return {
          run: async (argv) => (log.push(["run", argv]), { exitCode, stdout: enc(stdout), stderr: enc(stderr) }),
          readFile: async (p) => {
            if (!(p in files)) throw new Error("no such file")
            return enc(files[p])
          },
          close: async () => log.push(["close"]),
        }
      },
    },
  }
}

describe("credentials", () => {
  test("luxor: options beat the environment, which has an order", () => {
    expect(credential("luxor", { luxorApiKey: " lx_a " }, { LUXOR_API_KEY: "lx_b" })).toBe("lx_a")
    expect(credential("luxor", {}, { LUXOR_API_KEY: "lx_b", TENKI_API_KEY: "tk_c" })).toBe("lx_b")
    expect(credential("luxor", {}, { TENKI_API_KEY: "tk_c" })).toBe("tk_c")
    expect(credential("luxor", {}, {})).toBeUndefined()
  })
  test("docker needs none, e2b needs its key", () => {
    expect(configured("docker", {}, {})).toBe(true)
    expect(configured("e2b", {}, {})).toBe(false)
    expect(configured("e2b", {}, { E2B_API_KEY: "e2b_x" })).toBe(true)
    expect(configured("daytona", { daytonaApiKey: "d" }, {})).toBe(true)
  })
})

describe("helpers", () => {
  test("tenki is luxor, default is luxor", () => {
    expect(providerOf({ provider: "TENKI" })).toBe("luxor")
    expect(providerOf({}, { provider: "e2b" })).toBe("e2b")
    expect(providerOf({})).toBe("luxor")
  })
  test("timeout is clamped", () => {
    expect(clampTimeout(undefined)).toBe(300)
    expect(clampTimeout(-5)).toBe(300)
    expect(clampTimeout(9999)).toBe(540)
    expect(clampTimeout(60.9)).toBe(60)
  })
  test("tail keeps the end", () => {
    expect(tail("abc", 10)).toBe("abc")
    expect(tail("x".repeat(30) + "END", 5)).toMatch(/^\[…28 characters cut\]\nxxEND$/)
  })
  test("shellQuote survives a quote", () => {
    expect(shellQuote("it's")).toBe(`'it'\\''s'`)
  })
})

describe("run on Luxor", () => {
  test("runs under sh -lc, reads files, always closes", async () => {
    const log = []
    const tools = makeTools({ luxorApiKey: "lx_k" }, fakeLuxor(log, { files: { "/a.txt": "hello" } }), {})
    const out = await tools.run.execute({ command: "echo hi", fetch: ["/a.txt", "/missing"] })
    expect(out).toMatchObject({ provider: "luxor", exitCode: 0, stdout: "hi\n", files: { "/a.txt": "hello" } })
    expect(out.fileErrors).toEqual({ "/missing": "no such file" })
    expect(log.map((e) => e[0])).toEqual(["create", "run", "close"])
    expect(log[0][1].authToken).toBe("lx_k")
    expect(log[1][1]).toEqual(["sh", "-lc", "echo hi"])
  })
  test("a failing command is a result, not an error, and still closes", async () => {
    const log = []
    const tools = makeTools({ luxorApiKey: "k" }, fakeLuxor(log, { exitCode: 2, stderr: "boom" }), {})
    const out = await tools.run.execute({ command: "false" })
    expect(out.exitCode).toBe(2)
    expect(out.stderr).toBe("boom")
    expect(log.at(-1)).toEqual(["close"])
  })
  test("no key is a clear error and creates nothing", async () => {
    const log = []
    const tools = makeTools({}, fakeLuxor(log), {})
    await expect(tools.run.execute({ command: "ls" })).rejects.toThrow(/LUXOR_API_KEY/)
    expect(log).toEqual([])
  })
  test("closes even when running throws", async () => {
    let closed = false
    await expect(
      runLuxor(
        { auth: "k", command: "x", timeoutSeconds: 1 },
        { factory: async () => ({ run: async () => { throw new Error("net") }, readFile: async () => enc(""), close: async () => { closed = true } }) },
      ),
    ).rejects.toThrow("net")
    expect(closed).toBe(true)
  })
  test("empty command and unknown provider are refused", async () => {
    const tools = makeTools({ luxorApiKey: "k" }, {}, {})
    await expect(tools.run.execute({ command: "  " })).rejects.toThrow(/empty/)
    await expect(tools.run.execute({ command: "ls", provider: "nope" })).rejects.toThrow(/Unknown sandbox provider/)
  })
  test("output is cut to its end", async () => {
    const tools = makeTools({ luxorApiKey: "k" }, fakeLuxor([], { stdout: "a".repeat(50_000) + "TAIL" }), {})
    const out = await tools.run.execute({ command: "x" })
    expect(out.stdout.endsWith("TAIL")).toBe(true)
    expect(out.stdout.length).toBeLessThan(20_100)
  })
})

describe("run through Sandbox SDK", () => {
  function fakeSdk(log, { ok = true, exitCode = 0, timedOut = false, unsupportedFirst = false } = {}) {
    class SandboxError extends Error {
      constructor(code) { super(code); this.code = code }
    }
    let calls = 0
    return {
      load: async (name) => (log.push(["load", name]), { name }),
      sdk: {
        SandboxError,
        createSandbox: async (provider, opts) => {
          log.push(["create", opts])
          if (unsupportedFirst && calls++ === 0) throw new SandboxError("unsupported")
          return {
            run: async (cmd, o) => (log.push(["run", cmd, o]), { ok, exitCode, timedOut, stdout: "out", stderr: "err" }),
            files: { read: async (p) => enc("file:" + p) },
            destroy: async () => log.push(["destroy"]),
          }
        },
      },
    }
  }
  test("creates with a lifetime, runs, reads, destroys", async () => {
    const log = []
    const r = await runSdk({ provider: "docker", command: "echo 'x'", timeoutSeconds: 10, fetch: ["/f"] }, fakeSdk(log))
    expect(r).toMatchObject({ exitCode: 0, stdout: "out", files: { "/f": "file:/f" } })
    expect(log[1][1].timeoutMs).toBe(10_000 + 300_000)
    expect(log[2][1]).toBe(`sh -lc 'echo '\\''x'\\'''`)
    expect(log.at(-1)).toEqual(["destroy"])
  })
  test("retries without a lifetime when the provider cannot enforce one", async () => {
    const log = []
    await runSdk({ provider: "e2b", command: "x", timeoutSeconds: 5 }, fakeSdk(log, { unsupportedFirst: true }))
    const creates = log.filter((e) => e[0] === "create")
    expect(creates).toHaveLength(2)
    expect("timeoutMs" in creates[1][1]).toBe(false)
  })
  test("a timeout has exit code 124 and says so", async () => {
    const r = await runSdk({ provider: "docker", command: "sleep 9", timeoutSeconds: 3 }, fakeSdk([], { ok: false, exitCode: null, timedOut: true }))
    expect(r.exitCode).toBe(124)
    expect(r.timedOut).toBe(true)
    expect(r.stderr).toMatch(/timed out after 3s/)
  })
  test("through the tool: e2b without its key is refused", async () => {
    const tools = makeTools({}, {}, {})
    await expect(tools.run.execute({ command: "ls", provider: "e2b" })).rejects.toThrow(/E2B_API_KEY/)
  })
})

describe("status", () => {
  test("lists what is ready, never a key", async () => {
    const tools = makeTools({ luxorApiKey: "lx_secret" }, {}, {})
    const out = await tools.status.execute({})
    expect(out.default).toBe("luxor")
    expect(out.providers.luxor.ready).toBe(true)
    expect(out.providers.e2b.ready).toBe(false)
    expect(out.providers.docker.ready).toBe(true)
    expect(JSON.stringify(out)).not.toContain("lx_secret")
  })
})

describe("docker socket", () => {
  test("uses the selected context's unix socket", async () => {
    expect(await activeDockerHost({}, async () => "unix:///Users/x/.colima/default/docker.sock\n")).toBe("unix:///Users/x/.colima/default/docker.sock")
  })
  test("leaves it to the SDK when DOCKER_HOST is set, the CLI fails, or it is not a socket", async () => {
    expect(await activeDockerHost({ DOCKER_HOST: "tcp://h:2375" }, async () => "unix:///a")).toBeUndefined()
    expect(await activeDockerHost({}, async () => { throw new Error("no docker") })).toBeUndefined()
    expect(await activeDockerHost({}, async () => "ssh://host")).toBeUndefined()
  })
})
