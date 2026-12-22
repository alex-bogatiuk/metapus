/* Run from frontend with METAPUS_LIST_WIRE_DIR pointing to TestListWireFixture output. */
const { createServer, request } = require("node:http")
const { readFileSync, writeFileSync, mkdirSync, rmSync, existsSync } = require("node:fs")
const { join } = require("node:path")
const { spawn } = require("node:child_process")
const { chromium } = require("@playwright/test")

const directory = process.env.METAPUS_LIST_WIRE_DIR
if (!directory) throw new Error("METAPUS_LIST_WIRE_DIR is required")
const raw = readFileSync(join(directory, "identity"))
const gzip = readFileSync(join(directory, "gzip"))
const route = join(__dirname, "../app/stage7-profile")
const port = Number(process.env.E2E_FRONTEND_PORT || 3197)
const upstream = createServer((req, res) => {
    const params = new URL(req.url, "http://localhost").searchParams
    const accept = req.headers["accept-encoding"] || ""
    const useGzip = params.get("encoding") !== "identity" && accept.split(",").some(coding => coding.trim() === "gzip")
    res.setHeader("Content-Type", "application/json; charset=utf-8")
    res.setHeader("Vary", "Accept-Encoding")
    if (useGzip) res.setHeader("Content-Encoding", "gzip")
    const data = useGzip ? gzip : raw
    if (params.get("paced") !== "1") { res.end(data); return }
    // An identical 4 Mbps response link for both encodings, plus 20ms latency.
    let offset = 0
    const send = () => {
        if (res.destroyed) return
        const end = Math.min(offset + 4096, data.length)
        res.write(data.subarray(offset, end))
        offset = end
        if (offset === data.length) res.end()
        else setTimeout(send, 4096 / 500)
    }
    setTimeout(send, 20)
})
function fetchWire(url, acceptEncoding) {
    return new Promise((resolve, reject) => {
        request(url, { headers: { "Accept-Encoding": acceptEncoding } }, res => {
            let bytes = 0
            res.on("data", chunk => bytes += chunk.length)
            res.on("end", () => resolve({status: res.statusCode, bytes, encoding: res.headers["content-encoding"], vary: res.headers.vary}))
            res.on("error", reject)
        }).on("error", reject).end()
    })
}
function percentile(samples) {
    samples.sort((a,b)=>a-b)
    return { p50: samples[Math.floor(samples.length*.5)], p95: samples[Math.floor(samples.length*.95)] }
}
async function main() {
    if (existsSync(route)) throw new Error("Refusing to overwrite an existing route")
    await new Promise(resolve => upstream.listen(0, "127.0.0.1", resolve))
    const origin = "http://127.0.0.1:" + upstream.address().port
    mkdirSync(route)
    writeFileSync(join(route, "page.tsx"), 'export { default } from "@/tests/fixtures/list-performance-page"\n')
    const next = spawn(process.execPath, ["node_modules/next/dist/bin/next", "dev", "--port", String(port)], {
        cwd: join(__dirname, ".."), stdio: "inherit", env: {...process.env, API_PROXY_URL: origin, METAPUS_CONFIGURATION:"trade"},
    })
    let browser
    const base="http://127.0.0.1:"+port
    try {
        for(let i=0;i<100;i++){
            if (await fetch(base+"/stage7-profile").then(r=>r.ok).catch(()=>false)) break
            if (i===99) throw new Error("Next.js did not start")
            await new Promise(resolve=>setTimeout(resolve,300))
        }
        for(const target of [origin,base]) for(const encoding of ["identity","gzip","gzip;q=0"]){
            console.log("WIRE",target,encoding,await fetchWire(target+"/api/v1/list",encoding))
        }
        browser=await chromium.launch()
        const page=await browser.newPage({viewport:{width:1280,height:800}})
        await page.goto(base+"/stage7-profile")
        await page.getByRole("button",{name:"Run profile"}).click()
        await page.waitForFunction(()=>document.querySelector('[data-testid="profile-result"]')?.textContent?.startsWith("{"))
        console.log("BROWSER",await page.getByTestId("profile-result").textContent())
        const input=page.getByRole("textbox",{name:"Draft input"})
        await input.focus()
        const samples=[]
        for (let i=0;i<55;i++){
            const start=performance.now()
            await input.press("a")
            await page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>resolve())))
            if(i>=5)samples.push(performance.now()-start)
        }
        console.log("DRAFT input-to-frame",percentile(samples),"len", (await input.inputValue()).length)
        const timings=await page.evaluate(async()=>{
            const samples={identity:[],gzip:[]}
            for(let i=0;i<23;i++) for(const encoding of ["identity","gzip"]){
                const start=performance.now()
                const r=await fetch("/api/v1/list?paced=1&encoding="+encoding,{cache:"no-store"})
                await r.arrayBuffer()
                if(i>=3)samples[encoding].push(performance.now()-start)
            }
            return samples
        })
        console.log("TRANSFER 4Mbps 20ms",Object.fromEntries(Object.entries(timings).map(([key,values])=>[key,percentile(values)])))
    }finally{
        await browser?.close()
        next.kill("SIGTERM")
        if (next.exitCode===null && next.signalCode===null) await new Promise(resolve=>next.once("exit",resolve))
        rmSync(route,{recursive:true})
        // Next's dev type generator retains the transient route until another
        // server start. Remove just this generated directory if it is stale.
        const generatedTypes=join(__dirname,"../.next/dev/types")
        const validator=join(generatedTypes,"validator.ts")
        if(existsSync(validator) && readFileSync(validator,"utf8").includes("stage7-profile")) {
            rmSync(generatedTypes,{recursive:true})
        }
        upstream.close()
    }
}
main().catch(error=>{console.error(error);upstream.close();process.exitCode=1})
