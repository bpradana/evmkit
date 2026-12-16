import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { createServer } from "node:http";
import { once } from "node:events";
import { setTimeout as sleep } from "node:timers/promises";
import pg from "pg";

const upstream = process.env.BENCH_UPSTREAM;
const adminURL = process.env.BENCH_ADMIN_DSN;
const baseline = process.env.BENCH_BASELINE_BINARY;
assert(upstream && adminURL, "set BENCH_UPSTREAM and BENCH_ADMIN_DSN");

const referenceQuery = {
  jsonrpc: "2.0",
  id: 1,
  method: "eth_getLogs",
  params: [{
    fromBlock: "0x16e3600",
    toBlock: "0x16e361f",
    address: "0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48",
    topics: ["0xddf252ad1be2c89b69c2b068fc378daa952ba7f163c4a11628f55a4df523b3ef"],
  }],
};

const reference = await fetch(upstream, {
  method: "POST",
  headers: { "content-type": "application/json" },
  body: JSON.stringify(referenceQuery),
  signal: AbortSignal.timeout(30_000),
}).then((reply) => reply.json());
assert(!reference.error, JSON.stringify(reference.error));
const sortRows = (rows) => rows.sort((a, b) => a.id.localeCompare(b.id, "en"));
const expected = sortRows(reference.result.map((log) => ({
  id: `${log.blockHash.toLowerCase()}:${BigInt(log.logIndex)}`,
  block_number: BigInt(log.blockNumber).toString(),
  sender: "0x" + log.topics[1].slice(-40).toLowerCase(),
  recipient: "0x" + log.topics[2].slice(-40).toLowerCase(),
  amount: BigInt(log.data).toString(),
})));
assert(expected.length > 0, "mainnet benchmark window has no events");
console.log(JSON.stringify({ blocks: 32, logs: expected.length }));

let requests = 0;
let calls = 0;
let rpcFailures = 0;
const proxy = createServer(async (incoming, outgoing) => {
  try {
    const chunks = [];
    for await (const chunk of incoming) chunks.push(chunk);
    const raw = Buffer.concat(chunks);
    const payload = JSON.parse(raw);
    requests++;
    calls += Array.isArray(payload) ? payload.length : 1;
    const reply = await fetch(upstream, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: raw,
      signal: AbortSignal.timeout(45_000),
    });
    const body = Buffer.from(await reply.arrayBuffer());
    if (!reply.ok) {
      rpcFailures++;
    } else {
      const messages = JSON.parse(body);
      rpcFailures += (Array.isArray(messages) ? messages : [messages]).filter((response) => response.error).length;
    }

    outgoing.writeHead(reply.status, { "content-type": "application/json" });
    outgoing.end(body);
  } catch {
    rpcFailures++;
    outgoing.writeHead(502);
    outgoing.end("benchmark RPC proxy unavailable");
  }
});

function listen(server) {
  return new Promise((resolve) => server.listen(0, "127.0.0.1", () => resolve(server.address().port)));
}

const rpc = `http://127.0.0.1:${await listen(proxy)}`;
const admin = new pg.Client({ connectionString: adminURL });
await admin.connect();

async function trial(engine, n) {
  const dbName = `evm_bench_${process.pid}_${engine}_${n}`;
  await admin.query(`CREATE DATABASE ${dbName}`);
  const dsn = new URL(adminURL);
  dsn.pathname = "/" + dbName;
  const db = new pg.Client({ connectionString: dsn.href });
  let child;
  let exited;
  let childLog = "";

  try {
    await db.connect();
    const socket = createServer();
    const port = await listen(socket);
    await new Promise((resolve, reject) => socket.close((err) => err ? reject(err) : resolve()));

    requests = calls = rpcFailures = 0;
    const started = performance.now();
    let elapsed;
    child = engine !== "ponder"
      ? spawn(engine === "baseline" ? baseline : "./evmkit-bench", [], {
        env: { ...process.env, BENCH_RPC: rpc, DATABASE_URL: dsn.href },
      })
      : spawn("./node_modules/.bin/ponder", ["start", "--schema", "public", "--hostname", "127.0.0.1", "--port", String(port)], {
        env: { ...process.env, BENCH_RPC: rpc, DATABASE_URL: dsn.href, PONDER_TELEMETRY_DISABLED: "1" },
      });
    exited = once(child, "exit");
    for (const stream of [child.stdout, child.stderr]) {
      stream.on("data", (data) => { childLog = (childLog + data).slice(-10000); });
    }

    if (engine !== "ponder") {
      const [code] = await exited;
      assert.equal(code, 0, childLog);
      elapsed = performance.now() - started;
    } else {
      const ready = (async () => {
        while (performance.now() - started < 180_000) {
          const status = await fetch(`http://127.0.0.1:${port}/ready`, {
            signal: AbortSignal.timeout(2_000),
          }).catch(() => undefined);
          if (status?.ok) return performance.now() - started;
          await sleep(100);
        }

        throw new Error("Ponder did not complete the pinned window");
      })();
      elapsed = await Promise.race([ready, exited.then(([code]) => {
        throw new Error(`Ponder exited with ${code}`);
      })]);
    }

    const counters = { requests, calls, rpcFailures };
    const actual = await db.query("SELECT id,block_number,sender,recipient,amount FROM public.transfers");
    assert.deepEqual(sortRows(actual.rows), expected);
    const phases = engine === "ponder" ? undefined : JSON.parse(childLog.trim());
    console.log(JSON.stringify({ engine, trial: n, seconds: elapsed / 1000, ...counters, phases }));
  } catch (err) {
    console.error(childLog);
    throw err;
  } finally {
    if (child && child.exitCode === null && child.signalCode === null) {
      child.kill("SIGTERM");
      await Promise.race([exited, sleep(4_000, null, { ref: false })]);
      if (child.exitCode === null && child.signalCode === null) child.kill("SIGKILL");
    }
    await db.end();
    await admin.query(`DROP DATABASE ${dbName} WITH (FORCE)`);
  }
}

try {
  const trials = Number(process.env.BENCH_TRIALS ?? 3);
  for (let n = 1; n <= trials; n++) {
    const engines = baseline ? ["baseline", "evmkit", "ponder"] : ["evmkit", "ponder"];
    const offset = (n - 1) % engines.length;
    for (const engine of [...engines.slice(offset), ...engines.slice(0, offset)]) {
      await trial(engine, n);
    }
  }
} finally {
  await admin.end();
  proxy.close();
}
