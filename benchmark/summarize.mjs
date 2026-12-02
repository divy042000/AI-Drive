// Summarise benchmark runs into numbers with no file paths in them (safe to publish).
//   node benchmark/summarize.mjs [benchmark/runs/<file>.jsonl ...]   (default: every file in runs/)
import { readFileSync, readdirSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const files = process.argv.length > 2
  ? process.argv.slice(2).map((f) => resolve(f))
  : readdirSync(join(here, "runs")).filter((f) => f.endsWith(".jsonl")).map((f) => join(here, "runs", f));

const recs = files.flatMap((f) => readFileSync(f, "utf8").split("\n").filter(Boolean).map((l) => JSON.parse(l)));
const median = (a) => { const s = [...a].sort((x, y) => x - y); return s.length ? (s.length % 2 ? s[(s.length - 1) / 2] : (s[s.length / 2 - 1] + s[s.length / 2]) / 2) : NaN; };
const mean = (a) => a.reduce((x, y) => x + y, 0) / (a.length || 1);

const byCond = {};
for (const r of recs) (byCond[r.cond] ??= []).push(r);

const stat = (rs) => ({
  runs: rs.length,
  correct: rs.filter((r) => r.correct).length,
  calls_median: median(rs.map((r) => r.tool_calls)),
  calls_mean: mean(rs.map((r) => r.tool_calls)),
  turns_median: median(rs.map((r) => r.turns ?? 0)),
  input_tokens_median: median(rs.map((r) => r.input_tokens)),
  output_tokens_median: median(rs.map((r) => r.output_tokens)),
  cost_median: median(rs.map((r) => r.cost_usd ?? 0)),
  cost_total: rs.reduce((a, r) => a + (r.cost_usd ?? 0), 0),
  seconds_median: median(rs.map((r) => r.seconds)),
  find_used: rs.filter((r) => (r.tools?.mcp__aidrive__find ?? 0) > 0).length,
});

const out = {};
for (const [c, rs] of Object.entries(byCond)) out[c] = stat(rs);
console.log(JSON.stringify(out, null, 2));

const ratio = (a, b) => (b > 0 ? (a / b).toFixed(2) + "x" : "n/a");
for (const other of ["aidrive", "aidrive-hint"]) {
  if (!(out.agent && out[other])) continue;
  console.log(`\nagent-only compared with "${other}" (higher = AI-Drive saves more):`);
  console.log("  tool calls (median):   ", ratio(out.agent.calls_median, out[other].calls_median));
  console.log("  tool calls (mean):     ", ratio(out.agent.calls_mean, out[other].calls_mean));
  console.log("  turns (median):        ", ratio(out.agent.turns_median, out[other].turns_median));
  console.log("  input tokens (median): ", ratio(out.agent.input_tokens_median, out[other].input_tokens_median));
  console.log("  cost (median):         ", ratio(out.agent.cost_median, out[other].cost_median));
  console.log("  time (median):         ", ratio(out.agent.seconds_median, out[other].seconds_median));
}

console.log("\nper category (correct / runs, median tool calls, median cost): agent | aidrive | aidrive-hint");
for (const cat of [...new Set(recs.map((r) => r.category ?? "named"))]) {
  const cells = ["agent", "aidrive", "aidrive-hint"].map((c) => {
    const rs = recs.filter((r) => (r.category ?? "named") === cat && r.cond === c);
    if (!rs.length) return "-";
    return `${rs.filter((r) => r.correct).length}/${rs.length} calls ${median(rs.map((r) => r.tool_calls))} $${median(rs.map((r) => r.cost_usd ?? 0)).toFixed(3)}`;
  });
  console.log(`  ${cat.padEnd(13)} ${cells.join(" | ")}`);
}

console.log("\nper task (median over runs): tool calls agent -> aidrive -> aidrive-hint");
const tasks = [...new Set(recs.map((r) => r.task))].sort((a, b) => a - b);
const med = (t, c, f) => median(recs.filter((r) => r.task === t && r.cond === c).map(f));
for (const t of tasks) {
  console.log(
    `  task ${String(t).padStart(2)}: ${med(t, "agent", (r) => r.tool_calls)} -> ${med(t, "aidrive", (r) => r.tool_calls)} -> ${med(t, "aidrive-hint", (r) => r.tool_calls)}` +
      `   cost $${med(t, "agent", (r) => r.cost_usd ?? 0).toFixed(3)} -> $${med(t, "aidrive", (r) => r.cost_usd ?? 0).toFixed(3)} -> $${med(t, "aidrive-hint", (r) => r.cost_usd ?? 0).toFixed(3)}`,
  );
}
