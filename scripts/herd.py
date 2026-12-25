#!/usr/bin/env python3
"""Start and track the worker sessions of /herd: Claude Code sessions in Herdr tabs, led by the caller.

    scripts/herd.py preflight                     check Herdr, print the leader's address and space
    scripts/herd.py init "<goal>"                 make a run folder .herd/<run>/ and print its path
    scripts/herd.py spawn --run R --name w1-api --model sonnet [--effort high] [--agent NAME]
                          [--worktree] [--mode auto]
                                                  start a worker from R/<name>.brief.md in a new tab
    scripts/herd.py ls --run R                    the run's workers and their live status
    scripts/herd.py context --run R [name ...]    how much of each worker's context is used
    scripts/herd.py clear --run R name            run /clear in an idle worker and check it worked
    scripts/herd.py send --run R name '<message>' send an instruction; refused when the worker has
                                                  used more than 60% of its context
    scripts/herd.py stop --run R [name ...]       end workers (all when no name); worktrees stay

Run it from the leader's own Claude Code session inside a Herdr tab: the workers become children
of that terminal ($HC_TERMINAL_ID), so their reports and blocked states reach the leader, and they
end when the leader's session ends. Output is JSON. Errors go to stderr with exit code 1.
"""

import argparse
import datetime
import fcntl
import json
import os
import re
import shutil
import subprocess
import sys
import time
from pathlib import Path

MODELS = {
    "fable": "claude-fable-5-2",
    "opus": "claude-opus-5-6",
    "sonnet": "claude-sonnet-5-6",
    "haiku": "claude-haiku-5-5",
}
EFFORTS = ("low", "medium", "high", "xhigh", "max")
MODES = ("auto", "acceptEdits", "manual", "plan")
NAME = re.compile(r"^[a-z0-9][a-z0-9_-]{0,31}$")
ADDRESS_LIKE = re.compile(r"^t[0-9a-z]{1,4}$")  # hc reads these as terminal addresses
RESERVED = {"leader", "ls", "all", "any"}
MAX_USED = 60  # percent of its context a worker may have used when it gets an instruction
LEFT = re.compile(r"\b(\d{1,3})% left\s*$")  # last part of the user's Claude Code status line


def fail(message):
    print(json.dumps({"error": message}), file=sys.stderr)
    sys.exit(1)


def run(argv, check=True):
    result = subprocess.run(argv, capture_output=True, text=True)
    if check and result.returncode != 0:
        fail(f"{' '.join(argv[:3])}: {(result.stderr or result.stdout).strip()}")
    return result


def parse_json(text, what):
    try:
        return json.loads(text)
    except json.JSONDecodeError:
        fail(f"{what}: not JSON: {text[:200]}")


def run_json(argv):
    return parse_json(run(argv).stdout, " ".join(argv[:3]))


def repo_root():
    return Path(run(["git", "rev-parse", "--show-toplevel"]).stdout.strip())


def leader_context():
    for tool in ("hc", "herdr-app", "git"):
        if not shutil.which(tool):
            fail(f"{tool} is not on PATH: /herd only works inside Herdr")
    leader = os.environ.get("HC_TERMINAL_ID")
    if not leader:
        fail("HC_TERMINAL_ID is not set: start Claude Code in a Herdr tab, then run /herd there")
    app = run(["herdr-app", "ls"], check=False)
    if app.returncode != 0:
        fail("the Herdr window is not running (herdr-app ls failed): open Herdr first")
    layout = parse_json(app.stdout, "herdr-app ls")
    for space in layout.get("spaces", []):
        for tab in space.get("tabs", []):
            if any(t.get("terminal") == leader for t in tab.get("terminals", [])):
                return {"leader": leader, "space": space["id"], "space_name": space.get("name"),
                        "tab": tab["id"]}
    fail(f"terminal {leader} is not shown in the Herdr window: run /herd from a visible Herdr tab")


def load_roster(run_dir):
    path = run_dir / "roster.json"
    return json.loads(path.read_text()) if path.exists() else {"workers": []}


def save_roster(run_dir, roster):
    tmp = run_dir / "roster.json.tmp"
    tmp.write_text(json.dumps(roster, indent=2) + "\n")
    os.replace(tmp, run_dir / "roster.json")  # atomic: a reader never sees half a file


class locked:
    """Exclusive lock on the run folder, so parallel spawn/stop calls cannot overwrite each other."""

    def __init__(self, run_dir):
        self.path = run_dir / ".lock"

    def __enter__(self):
        self.fh = open(self.path, "w")
        fcntl.flock(self.fh, fcntl.LOCK_EX)

    def __exit__(self, *_):
        self.fh.close()


def run_path(value):
    path = Path(value).resolve()
    if not (path / "goal.md").exists():
        fail(f"{path} is not a herd run folder (no goal.md): use the path that init printed")
    return path


def cmd_preflight(_):
    ctx = leader_context()
    root = repo_root()
    dirty = run(["git", "-C", str(root), "status", "--porcelain"]).stdout.strip()
    live = [t.get("name") or t.get("address") for t in run_json(["hc", "ls", "--json"]).get("terminals", [])
            if t.get("parent") == ctx["leader"] and t.get("state") == "live"]
    print(json.dumps({**ctx, "root": str(root), "config_dir": os.environ.get("CLAUDE_CONFIG_DIR"),
                      "uncommitted_changes": bool(dirty), "live_children": live, "models": MODELS},
                     indent=2))


def cmd_init(args):
    ctx = leader_context()
    root = repo_root()
    stamp = datetime.datetime.now().strftime("%Y%m%d-%H%M%S")
    for n in range(100):
        run_id = stamp if n == 0 else f"{stamp}-{n}"
        run_dir = root / ".herd" / run_id
        try:
            run_dir.mkdir(parents=True)
            break
        except FileExistsError:
            continue
    else:
        fail("could not make a run folder")
    (run_dir / "goal.md").write_text(f"# Goal\n\n{args.goal.strip()}\n")
    (run_dir / "baseline.txt").write_text(
        run(["git", "-C", str(root), "status", "--porcelain"]).stdout)  # dirty before the run
    (run_dir / "decisions.md").write_text("# Decisions\n\n| When | Worker | Question | Answer | By |\n"
                                          "|------|--------|----------|--------|----|\n")
    save_roster(run_dir, {"run": run_id, "leader": ctx["leader"], "space": ctx["space"],
                          "root": str(root), "workers": []})
    print(json.dumps({"run": run_id, "run_dir": str(run_dir)}, indent=2))


def find_tab(address, tries=20):
    for _ in range(tries):
        listing = run(["herdr-app", "ls"], check=False)
        try:
            layout = json.loads(listing.stdout)
        except json.JSONDecodeError:
            layout = {}
        for space in layout.get("spaces", []):
            for tab in space.get("tabs", []):
                terminals = tab.get("terminals", [])
                if any(t.get("terminal") == address for t in terminals):
                    return tab["id"] if len(terminals) == 1 else None  # never rename a shared tab
        time.sleep(0.25)
    return None


def cmd_spawn(args):
    run_dir = run_path(args.run)
    with locked(run_dir):
        spawn_locked(args, run_dir)


def rollback(root, cwd, branch):
    run(["git", "-C", str(root), "worktree", "remove", "--force", str(cwd)], check=False)
    run(["git", "-C", str(root), "branch", "-D", branch], check=False)


def spawn_locked(args, run_dir):
    roster = load_roster(run_dir)
    ctx = leader_context()
    if ctx["leader"] != roster["leader"]:
        fail(f"this run belongs to leader {roster['leader']}, not {ctx['leader']}")
    if not NAME.match(args.name):
        fail("name must be 1-32 characters of a-z 0-9 - _, starting with a letter or digit")
    if ADDRESS_LIKE.match(args.name) or args.name in RESERVED:
        fail(f"{args.name} looks like a terminal address or a reserved word: pick another name")
    if any(w["name"] == args.name for w in roster["workers"]):
        fail(f"{args.name} is already in this run")
    live = {t.get("name") for t in run_json(["hc", "ls", "--json"]).get("terminals", [])
            if t.get("state") == "live"}
    if args.name in live:
        fail(f"a live terminal is already named {args.name}")
    model = MODELS.get(args.model, args.model)
    if not model.startswith("claude-"):
        fail(f"unknown model {args.model}: use {', '.join(MODELS)} or a claude-* id")
    brief = run_dir / f"{args.name}.brief.md"
    if not brief.exists():
        fail(f"write the brief first: {brief}")
    claude = shutil.which("claude")
    if not claude:
        fail("claude is not on PATH")

    root = Path(roster["root"])
    if args.agent and not (root / ".claude" / "agents" / f"{args.agent}.md").exists():
        fail(f"no project agent {args.agent} in .claude/agents/")
    cwd, branch = root, None
    if args.worktree:
        branch = f"herd/{roster['run']}/{args.name}"
        cwd = run_dir / "worktrees" / args.name
        run(["git", "-C", str(root), "worktree", "add", "-b", branch, str(cwd), "HEAD"])

    task = (f"You are herd worker {args.name}; your leader is Herdr terminal {roster['leader']}. "
            f"Read your brief at {brief} and follow it. Talk only to the leader, with hc send.")
    argv = []
    if os.environ.get("CLAUDE_CONFIG_DIR"):
        # hc does not pass the caller's environment on: keep the leader's Claude profile.
        argv += ["env", f"CLAUDE_CONFIG_DIR={os.environ['CLAUDE_CONFIG_DIR']}"]
    # --add-dir takes several values: keep it ahead of other options so it cannot eat the task.
    argv += [claude, "--add-dir", str(run_dir), "--model", model, "--permission-mode", args.mode]
    if args.effort:
        argv += ["--effort", args.effort]
    if args.agent:
        argv += ["--agent", args.agent]
    argv += ["-n", args.name, task]

    launch = run(["hc", "run", "--bg", "--json", "--name", args.name, "--cwd", str(cwd),
                  "--label", f"herdr.space={roster['space']}",
                  "--label", f"herd.run={roster['run']}", "--"] + argv, check=False)
    address = None
    if launch.returncode == 0:
        try:
            address = json.loads(launch.stdout).get("address")
        except json.JSONDecodeError:
            pass
    if not address:
        if branch:
            rollback(root, cwd, branch)
        fail(f"hc run failed: {(launch.stderr or launch.stdout).strip()[:300]}")

    # Record the worker before anything else can fail, so ls and stop always see it.
    worker = {"name": args.name, "address": address, "model": model, "effort": args.effort,
              "agent": args.agent, "mode": args.mode, "cwd": str(cwd), "branch": branch,
              "tab": None, "brief": str(brief), "report": str(run_dir / f"{args.name}.report.md")}
    roster["workers"].append(worker)
    save_roster(run_dir, roster)

    tab = find_tab(address)
    renamed = False
    if tab:
        worker["tab"] = tab
        renamed = run(["herdr-app", "do", "tab.rename", "--id", tab, "--name", args.name],
                      check=False).returncode == 0
        save_roster(run_dir, roster)
    print(json.dumps({**worker, "tab_found": tab is not None, "tab_renamed": renamed}, indent=2))


def terminal_state(name):
    result = run(["hc", "get", name, "--json"], check=False)
    if result.returncode != 0:
        return {"state": "gone", "status": None}
    info = parse_json(result.stdout, "hc get")
    status = info.get("status")
    if isinstance(status, dict):  # hc reports {app, state}
        status = status.get("state")
    return {"state": info.get("state"), "status": status, "exit_code": info.get("exit_code")}


def cmd_ls(args):
    run_dir = run_path(args.run)
    workers = load_roster(run_dir)["workers"]
    print(json.dumps([{"name": w["name"], "address": w["address"], "model": w["model"],
                       "branch": w["branch"], "report_written": Path(w["report"]).exists(),
                       **terminal_state(w["address"])} for w in workers], indent=2))


def find_worker(run_dir, name):
    roster = load_roster(run_dir)
    if leader_context()["leader"] != roster["leader"]:
        fail(f"this run belongs to leader {roster['leader']}")
    for worker in roster["workers"]:
        if worker["name"] == name:
            return worker
    fail(f"not in this run: {name}")


def screen_lines(address):
    result = run(["hc", "read", "--lines", "0", "--json", address], check=False)
    if result.returncode != 0:
        return []
    text = parse_json(result.stdout, "hc read").get("text") or ""
    return [line.rstrip() for line in text.splitlines() if line.strip()]


def context_used(address):
    """Percent of context used, read from the status line just below the input box.

    0 when the status line shows no percentage: Claude Code has none until the first reply after a
    start or /clear. None when it cannot be read: a dialog covers it, or the tab is too narrow.
    """
    lines = screen_lines(address)
    box = [i for i, line in enumerate(lines) if line.startswith("\u276f")]  # the input prompt
    if not box:
        return None
    rules = [i for i in range(box[-1] + 1, len(lines)) if lines[i].lstrip().startswith("\u2500\u2500")]
    if not rules or rules[0] + 1 >= len(lines):
        return None
    status = lines[rules[0] + 1]
    left = LEFT.search(status)
    if left:
        return 100 - int(left.group(1))
    # A cut-off line may hide the percentage: only a complete "model | folder | ..." counts as fresh.
    return 0 if " | " in status and "\u2026" not in status and "%" not in status else None


def cmd_context(args):
    run_dir = run_path(args.run)
    workers = load_roster(run_dir)["workers"]
    unknown = set(args.names) - {w["name"] for w in workers}
    if unknown:
        fail(f"not in this run: {', '.join(sorted(unknown))}")
    report = []
    for w in workers:
        if args.names and w["name"] not in args.names:
            continue
        used = context_used(w["address"])
        report.append({"name": w["name"], "status": terminal_state(w["address"])["status"],
                       "used_percent": used, "max_percent": MAX_USED,
                       "may_instruct": used is not None and used <= MAX_USED})
    print(json.dumps(report, indent=2))


def cmd_clear(args):
    run_dir = run_path(args.run)
    with locked(run_dir):
        address = find_worker(run_dir, args.name)["address"]
        status = terminal_state(address)["status"]
        if status not in ("idle", "done"):
            fail(f"{args.name} is {status}: clear it only when its turn has ended")
        run(["hc", "keys", address, *"/clear"])
        time.sleep(0.5)
        prompt = [line for line in screen_lines(address) if line.startswith("\u276f")]
        if not prompt or prompt[-1].lstrip("\u276f").strip() != "/clear":
            fail(f"{args.name}: the input box does not hold just /clear, so it was not run. "
                 f"Look at it with: hc read {args.name} --lines 0")
        run(["hc", "keys", address, "enter"])
        for _ in range(40):
            time.sleep(0.5)
            if context_used(address) == 0:
                print(json.dumps({"name": args.name, "cleared": True, "used_percent": 0}, indent=2))
                return
        fail(f"{args.name}: sent /clear but could not confirm it: read its screen before you go on")


def cmd_send(args):
    run_dir = run_path(args.run)
    with locked(run_dir):
        worker = find_worker(run_dir, args.name)
        used = context_used(worker["address"])
        if used is None:
            fail(f"{args.name}: cannot read its context usage, so nothing was sent. "
                 f"Look at it with: hc read {args.name} --lines 0")
        if used > MAX_USED:
            fail(f"{args.name} has used {used}% of its context (limit {MAX_USED}%), so nothing was "
                 f"sent. Once its turn has ended, run: scripts/herd.py clear --run {run_dir} "
                 f"{args.name}, then send again")
        message = args.message
        if used == 0:  # a cleared worker knows nothing: point it back to its files
            notes = run_dir / f"{args.name}.notes.md"
            message = (f"You are herd worker {args.name} and your context is empty. First read your "
                       f"brief at {worker['brief']} and, if they exist, your notes at {notes} and "
                       f"your report at {worker['report']}. Then: {message}")
        run(["hc", "send", worker["address"], message])
    print(json.dumps({"name": args.name, "sent": True, "used_percent": used}, indent=2))


def cmd_stop(args):
    run_dir = run_path(args.run)
    with locked(run_dir):
        roster = load_roster(run_dir)
        if leader_context()["leader"] != roster["leader"]:
            fail(f"this run belongs to leader {roster['leader']}")
        workers = roster["workers"]
        names = set(args.names) or {w["name"] for w in workers}
        unknown = names - {w["name"] for w in workers}
        if unknown:
            fail(f"not in this run: {', '.join(sorted(unknown))}")
        # Also catch live children of this run that never reached the roster.
        listed = {w["address"] for w in workers}
        strays = [t["address"] for t in run_json(["hc", "ls", "--json"]).get("terminals", [])
                  if t.get("state") == "live" and (t.get("labels") or {}).get("herd.run") == roster["run"]
                  and t["address"] not in listed] if not args.names else []
        results = []
        for target, name in [(w["address"], w["name"]) for w in workers if w["name"] in names] + \
                            [(a, f"unlisted-{a}") for a in strays]:
            run(["hc", "kill", target], check=False)
            state = terminal_state(target)["state"]
            removed = state == "finished" and run(["hc", "rm", target], check=False).returncode == 0
            results.append({"name": name, "ended": state in ("finished", "gone"), "removed": removed})
        kept = [{"name": w["name"], "worktree": w["cwd"], "branch": w["branch"]}
                for w in workers if w["name"] in names and w["branch"]]
    print(json.dumps({"workers": results, "worktrees_kept": kept}, indent=2))


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="command", required=True)
    sub.add_parser("preflight").set_defaults(func=cmd_preflight)
    p = sub.add_parser("init")
    p.add_argument("goal")
    p.set_defaults(func=cmd_init)
    p = sub.add_parser("spawn")
    p.add_argument("--run", required=True)
    p.add_argument("--name", required=True)
    p.add_argument("--model", required=True, help=f"{', '.join(MODELS)} or a full model id")
    p.add_argument("--effort", choices=EFFORTS)
    p.add_argument("--agent", help="a project agent in .claude/agents/")
    p.add_argument("--worktree", action="store_true", help="own git worktree and branch")
    p.add_argument("--mode", choices=MODES, default="auto", help="permission mode (default auto)")
    p.set_defaults(func=cmd_spawn)
    p = sub.add_parser("ls")
    p.add_argument("--run", required=True)
    p.set_defaults(func=cmd_ls)
    p = sub.add_parser("context")
    p.add_argument("--run", required=True)
    p.add_argument("names", nargs="*")
    p.set_defaults(func=cmd_context)
    p = sub.add_parser("clear")
    p.add_argument("--run", required=True)
    p.add_argument("name")
    p.set_defaults(func=cmd_clear)
    p = sub.add_parser("send")
    p.add_argument("--run", required=True)
    p.add_argument("name")
    p.add_argument("message")
    p.set_defaults(func=cmd_send)
    p = sub.add_parser("stop")
    p.add_argument("--run", required=True)
    p.add_argument("names", nargs="*")
    p.set_defaults(func=cmd_stop)
    args = parser.parse_args()
    args.func(args)


if __name__ == "__main__":
    main()
