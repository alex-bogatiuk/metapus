const { spawn } = require("node:child_process")
const { appendFileSync, cpSync, mkdirSync, mkdtempSync, readdirSync, rmSync, writeFileSync } = require("node:fs")
const { join } = require("node:path")
const { pathToFileURL } = require("node:url")
const { configure, root } = require("../../scripts/configure.cjs")

// Keep the generated routes, composition root and Next dev lock apart from
// the developer's running server. Dependencies are resolved from frontend.
const stagingRoot = join(root, ".next")
mkdirSync(stagingRoot, { recursive: true })
const staging = mkdtempSync(join(stagingRoot, "subordinate-e2e-"))

try {
    const excluded = new Set(["node_modules", "next.config.mjs", "playwright-report", "test-results", "tsconfig.tsbuildinfo"])
    for (const name of readdirSync(root)) {
        if (name.startsWith(".") || excluded.has(name)) continue
        cpSync(join(root, name), join(staging, name), { recursive: true })
    }

    configure("crypto", staging)
    appendFileSync(join(staging, "app/configuration.ts"), `
import { registerSubordinateTestContracts } from "@/tests/fixtures/subordinate-contracts"
registerSubordinateTestContracts()
`)
    const nextConfig = pathToFileURL(join(root, "next.config.mjs")).href
    writeFileSync(join(staging, "next.config.mjs"), `export { default } from ${JSON.stringify(nextConfig)}\n`)

    const next = join(root, "node_modules/next/dist/bin/next")
    const server = spawn(process.execPath, [next, "dev", "--turbopack", "--port", process.argv[2]], { cwd: staging, stdio: "inherit" })
    server.once("exit", (code) => {
        rmSync(staging, { recursive: true, force: true })
        process.exitCode = code ?? 0
    })
    server.once("error", (error) => {
        rmSync(staging, { recursive: true, force: true })
        console.error(error)
        process.exitCode = 1
    })
    for (const signal of ["SIGINT", "SIGTERM"]) {
        process.once(signal, () => server.kill(signal))
    }
} catch (error) {
    rmSync(staging, { recursive: true, force: true })
    throw error
}
