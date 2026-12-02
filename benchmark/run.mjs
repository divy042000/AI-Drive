// Phase 0 benchmark harness: how much does an AI agent spend finding things on this
// computer, with and without AI-Drive?
//
//   node benchmark/run.mjs --tasks benchmark/tasks.local.json [--runs 1] [--only 1,3] [--cwd DIR]
//
// For each task it runs Claude Code headlessly (claude -p) once per condition and
// records tool calls, turns, tokens, cost, time and whether the answer was right.
//   agent   : the agent's own tools only (Bash, Glob, Grep, Read)
//   aidrive : the same tools plus the AI-Drive "find" tool
// Results are appended to benchmark/runs/<timestamp>.jsonl (kept out of git:
// they contain your file paths). Summarise with: node benchmark/summarize.mjs
import { spawn } from "node:child_process";
import { mkdirSync, readFileSync, appendFileSync, writeFileSync, existsSync } from "node:fs";
import { resolve, dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { tmpdir } from "node:os";

const here = dirname(fileURLToPath(import.meta.url));
const args = Object.fromEntries(
  process.argv.slice(2).reduce((acc, a, i, all) => {
    if (a.startsWith("--")) acc.push([a.slice(2), all[i + 1] && !all[i + 1].startsWith("--") ? all[i + 1] : "true"]);
    return acc;
  }, []),
);
const tasksFile = resolve(args.tasks ?? join(here, "tasks.local.json"));
const runs = Number(args.runs ?? 1);
const only = args.only ? new Set(args.only.split(",").map(Number)) : null;
const cwd = resolve(args.cwd ?? process.env.USERPROFILE ?? ".");
const mcpExe = resolve(here, "..", "bin", "aidrive-mcp.exe");
if (!existsSync(mcpExe)) throw new Error(`build first: ${mcpExe} not found`);
const claudeBin = args.claude ?? "claude";
const maxTurns = String(args["max-turns"] ?? 25);

const mcpConfig = join(tmpdir(), "aidrive-bench-mcp.json");
writeFileSync(mcpConfig, JSON.stringify({ mcpServers: { aidrive: { command: mcpExe, args: [] } } }));

const tasks = JSON.parse(readFileSync(tasksFile, "utf8")).filter((t) => !only || only.has(t.id));
mkdirSync(join(here, "runs"), { recursive: true });
const outFile = join(here, "runs", `${new Date().toISOString().replace(/[:.]/g, "-")}.jsonl`);

const READ_ONLY_SUFFIX = " Do not create, change or delete any files. Reply with only the full path (or paths) you found.";

const conditions = {
  agent: ["--strict-mcp-config", "--allowedTools", "Bash,Glob,Grep,Read", "--disallowedTools", "Write,Edit,NotebookEdit"],
  aidrive: [
    "--mcp-config", mcpConfig, "--strict-mcp-config",
    "--allowedTools", "mcp__aidrive__find,Bash,Glob,Grep,Read",
    "--disallowedTools", "Write,Edit,NotebookEdit",
  ],
  // The same, plus the one-line hint that "aidrive setup" is planned to add to the agent's instructions.
  "aidrive-hint": [
    "--mcp-config", mcpConfig, "--strict-mcp-config",
    "--allowedTools", "mcp__aidrive__find,Bash,Glob,Grep,Read",
    "--disallowedTools", "Write,Edit,NotebookEdit",
    "--append-system-prompt",
    "To locate a file or folder by name anywhere on this computer, call the aidrive find tool (mcp__aidrive__find) first, before searching with Glob, Grep, Bash or PowerShell.",
  ],
  // No shell and no search tools (like a chat app with no file-system server): Read only.
  "noshell": ["--strict-mcp-config", "--allowedTools", "Read", "--disallowedTools", "Bash,Glob,Grep,Write,Edit,NotebookEdit"],
  "noshell-aidrive": [
    "--mcp-config", mcpConfig, "--strict-mcp-config",
    "--allowedTools", "mcp__aidrive__find,Read",
    "--disallowedTools", "Bash,Glob,Grep,Write,Edit,NotebookEdit",
    "--append-system-prompt",
    "To locate a file or folder by name anywhere on this computer, call the aidrive find tool (mcp__aidrive__find).",
  ],
};
const wanted =(args.conditions ?? "agent,aidrive,aidrive-hint").split(",");
for (const k of Object.keys(conditions)) if (!wanted.includes(k)) delete conditions[k];

function runClaude(prompt, condArgs) {
  return new Promise((resolveRun) => {
    const started = Date.now();
    const child = spawn(
      claudeBin,
      ["-p", "--output-format", "stream-json", "--verbose", "--no-session-persistence", "--max-turns", maxTurns, ...(args.model ? ["--model", args.model] : []), ...condArgs],
      { cwd, stdio: ["pipe", "pipe", "pipe"], windowsHide: true },
    );
    let buf = "";
    let stderr = "";
    const toolCalls = {};
    let final = null;
    const handleLine = (line) => {
      if (!line.trim()) return;
      let ev;
      try { ev = JSON.parse(line); } catch { return; }
      if (ev.type === "assistant") {
        for (const c of ev.message?.content ?? []) {
          if (c.type === "tool_use") toolCalls[c.name] = (toolCalls[c.name] ?? 0) + 1;
        }
      } else if (ev.type === "result") {
        final = ev;
      }
    };
    child.stdout.on("data", (d) => {
      buf += d.toString("utf8");
      let i;
      while ((i = buf.indexOf("\n")) >= 0) {
        handleLine(buf.slice(0, i));
        buf = buf.slice(i + 1);
      }
    });
    child.stderr.on("data", (d) => (stderr += d.toString("utf8")));
    const timer = setTimeout(() => child.kill(), 10 * 60 * 1000);
    child.on("close", (code) => {
      clearTimeout(timer);
      handleLine(buf);
      resolveRun({ code, final, toolCalls, stderr: stderr.slice(0, 500), ms: Date.now() - started });
    });
    child.stdin.end(prompt);
  });
}

const total = tasks.length * Object.keys(conditions).length * runs;
let done = 0;
for (let r = 1; r <= runs; r++) {
  for (const task of tasks) {
    // Alternate which condition goes first so neither always benefits from a warm cache.
    const names = Object.keys(conditions);
    const shift = (task.id + r) % names.length;
    const order = [...names.slice(shift), ...names.slice(0, shift)];
    for (const cond of order) {
      const res = await runClaude(task.prompt + READ_ONLY_SUFFIX, conditions[cond]);
      const u = res.final?.usage ?? {};
      const answer = res.final?.result ?? "";
      const must = task.expectAll ?? (task.expect ? [task.expect] : []);
      const correct = must.every((p) => new RegExp(p, "i").test(answer)) && !(task.forbid && new RegExp(task.forbid, "i").test(answer));
      const rec = {
        task: task.id, category: task.category ?? "named", cond, run: r, correct,
        tool_calls: Object.values(res.toolCalls).reduce((a, b) => a + b, 0),
        tools: res.toolCalls,
        turns: res.final?.num_turns ?? null,
        input_tokens: (u.input_tokens ?? 0) + (u.cache_creation_input_tokens ?? 0) + (u.cache_read_input_tokens ?? 0),
        fresh_input_tokens: (u.input_tokens ?? 0) + (u.cache_creation_input_tokens ?? 0),
        output_tokens: u.output_tokens ?? 0,
        cost_usd: res.final?.total_cost_usd ?? null,
        seconds: Math.round(res.ms / 100) / 10,
        is_error: res.final?.is_error ?? true,
        exit: res.code,
        answer: answer.slice(0, 300),
        stderr: res.stderr,
      };
      appendFileSync(outFile, JSON.stringify(rec) + "\n");
      done++;
      console.log(
        `[${done}/${total}] task ${task.id} ${cond.padEnd(7)} ${correct ? "OK " : "BAD"} calls=${rec.tool_calls} turns=${rec.turns} cost=$${rec.cost_usd?.toFixed(3)} ${rec.seconds}s`,
      );
    }
  }
}
console.log("results:", outFile);
