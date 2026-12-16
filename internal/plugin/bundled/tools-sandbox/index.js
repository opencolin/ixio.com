// Sandbox: tools that give every agent a disposable cloud machine, served by
// Magpie as `sandbox_run` and `sandbox_status`. See tools.js for the tools and
// README.md for the options. Only the plugin is exported here: Magpie calls
// every export of this module as a plugin.
import { makeTools } from "./tools.js"

export const Sandbox = async (_input, options = {}) => ({ tool: makeTools(options ?? {}) })
