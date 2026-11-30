#!/usr/bin/env bash
# PreToolUse-хук Antigravity: в цикле консенсуса Neon не запускает субагентов.
# Вызывается из .agents/hooks.json только при METAPUS_CONSENSUS=1 (его ставит bin/neon).
# Каждая попытка пишется в .agents/consensus/logs/blocked-subagents.jsonl.
set -euo pipefail

root=${METAPUS_CONSENSUS_ROOT:?}
input=$(cat)
mkdir -p "$root/.agents/consensus/logs"
python3 -c '
import json, sys, datetime
try:
    d = json.loads(sys.argv[1])
except ValueError:
    d = {}
call = d.get("toolCall") or {}
print(json.dumps({
    "ts": datetime.datetime.now(datetime.timezone.utc).isoformat(timespec="seconds"),
    "conversation": d.get("conversationId"),
    "model": d.get("modelName"),
    "tool": call.get("name"),
}, ensure_ascii=False))
' "$input" >>"$root/.agents/consensus/logs/blocked-subagents.jsonl"

printf '%s\n' '{"decision":"deny","reason":"Subagents are disabled in the Metapus consensus workflow. Do the work yourself, sequentially."}'
