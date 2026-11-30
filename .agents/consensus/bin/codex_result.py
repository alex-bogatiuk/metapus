#!/usr/bin/env python3
"""Итог вызова `codex exec --json` для bin/sol и bin/astra.

  codex_result.py <events> <session-file> <task-dir> <agent> <call> <seconds> <retry-file> <tempfail>

- сохраняет id сессии в <session-file>, если его там ещё нет (и при сбое:
  прерванный ход продолжают той же сессией);
- дописывает строку в <task-dir>/cost.jsonl: агент, вызов, статус, время, usage;
- лимит подписки: время сброса (+2 минуты) — в <retry-file>, выход <tempfail>;
- другая ошибка — выход 1.
"""
import datetime as dt
import json
import os
import re
import sys

events, session, task_dir, agent, call, seconds, retry_file, tempfail = sys.argv[1:]
error, usage = None, {}
for line in open(events):
    try:
        ev = json.loads(line)
    except ValueError:
        continue
    tid = ev.get("thread_id")
    if tid and not os.path.exists(session):
        open(session, "w").write(tid)
    if ev.get("type") in ("error", "turn.failed"):
        error = ev.get("message") or (ev.get("error") or {}).get("message")
    if ev.get("type") == "turn.completed":
        usage = ev.get("usage") or {}
        error = None  # ошибка, после которой ход всё же завершился, не считается


def retry_at(msg):
    # «… try again at 9:45 PM.» или «… try again at Nov 30th, 2026 9:45 PM.»
    m = re.search(r"try again at ([^.]+(?:\.\d+)?[^.]*)", msg, re.I)
    if not m:
        return None
    text = re.sub(r"(\d)(st|nd|rd|th)", r"\1", m.group(1)).strip()
    now = dt.datetime.now().astimezone()
    for fmt in ("%I:%M %p", "%b %d, %Y %I:%M %p", "%b %d %I:%M %p", "%H:%M"):
        try:
            t = dt.datetime.strptime(text, fmt)
        except ValueError:
            continue
        if fmt in ("%I:%M %p", "%H:%M"):
            t = now.replace(hour=t.hour, minute=t.minute, second=0, microsecond=0)
            if t <= now:
                t += dt.timedelta(days=1)
        else:
            t = t.replace(year=t.year if "%Y" in fmt else now.year, tzinfo=now.tzinfo)
        return t + dt.timedelta(minutes=2)
    return None


limited = bool(error and re.search(r"usage limit|rate limit|try again at", error, re.I))
status = "limit" if limited else ("error" if error else "ok")
with open(os.path.join(task_dir, "cost.jsonl"), "a") as f:
    f.write(json.dumps({"ts": dt.datetime.now(dt.timezone.utc).isoformat(timespec="seconds"),
                        "agent": agent, "call": call, "status": status, "seconds": int(seconds),
                        **usage}) + "\n")
if limited:
    at = retry_at(error)
    if at:
        open(retry_file, "w").write(at.isoformat(timespec="seconds"))
    print(f"{agent}: usage limit; retry at {at.isoformat(timespec='minutes') if at else 'unknown'}: {error}",
          file=sys.stderr)
    sys.exit(int(tempfail))
if error:
    sys.exit(f"{agent}: {error}")
