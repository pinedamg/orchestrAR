#!/usr/bin/env python3
"""Taskfile Engine: Deterministic zero-token Taskfile v3 CRUD, deep manifest inspection & generator."""

import argparse
import json
import re
import sys
from pathlib import Path
from typing import Any, Dict, List, Optional

try:
    import yaml
except ImportError:
    yaml = None


def _dump_yaml(data: Dict[str, Any]) -> str:
    """Format dictionary as Taskfile v3 YAML deterministically."""
    if yaml is not None:
        return yaml.dump(data, sort_keys=False, default_flow_style=False)
    lines = [f"version: '{data.get('version', '3')}'\n", "tasks:"]
    for name, task in data.get("tasks", {}).items():
        lines.append(f"  {name}:")
        if "desc" in task:
            lines.append(f"    desc: \"{task['desc']}\"")
        if "summary" in task:
            lines.append(f"    summary: \"{task['summary']}\"")
        if task.get("silent"):
            lines.append("    silent: true")
        if task.get("internal"):
            lines.append("    internal: true")
        if task.get("aliases"):
            lines.append(f"    aliases: [{', '.join(task['aliases'])}]")
        if task.get("deps"):
            lines.append(f"    deps: [{', '.join(task['deps'])}]")
        if task.get("cmds"):
            lines.append("    cmds:")
            for cmd in task["cmds"]:
                c = cmd.get("cmd", "") if isinstance(cmd, dict) else cmd
                lines.append(f"      - \"{c}\"")
        lines.append("")
    return "\n".join(lines).strip() + "\n"


def _load_yaml(content: str) -> Dict[str, Any]:
    """Parse YAML content using PyYAML or basic parser fallback."""
    if yaml is not None:
        return yaml.safe_load(content) or {}
    data: Dict[str, Any] = {"version": "3", "tasks": {}}
    current, in_cmds = None, False
    for line in [l.rstrip() for l in content.splitlines() if l.strip() and not l.strip().startswith("#")]:
        if line.startswith("  ") and not line.startswith("    ") and line.endswith(":"):
            current = line.strip()[:-1]
            data["tasks"][current] = {"cmds": []}
            in_cmds = False
        elif current and line.startswith("    "):
            s = line.strip()
            if s.startswith("desc:"):
                data["tasks"][current]["desc"] = s[5:].strip().strip("\"'")
            elif s.startswith("cmds:"):
                in_cmds = True
            elif in_cmds and s.startswith("- "):
                data["tasks"][current]["cmds"].append(s[2:].strip().strip("\"'"))
    return data


def _categorize(name: str) -> str:
    n = name.lower()
    if any(k in n for k in ["test", "spec", "check", "verify"]):
        return "test"
    if any(k in n for k in ["build", "bundle", "compile", "package", "dist"]):
        return "build"
    if any(k in n for k in ["dev", "start", "watch", "serve", "hot", "run"]):
        return "dev"
    if any(k in n for k in ["debug", "inspect", "devtools", "logs"]):
        return "debug"
    if any(k in n for k in ["deploy", "docker", "up", "down", "clean", "ops", "lint", "fmt", "tidy", "get"]):
        return "ops"
    return "scripts"


def deep_inspect(root: Path) -> Dict[str, Any]:
    """Deep inspect manifests across tech stacks."""
    inventory: Dict[str, Any] = {"detected_stacks": [], "manifests": [], "tasks": {}}
    tasks = inventory["tasks"]

    def add_t(name: str, desc: str, cmds: List[str], cat: Optional[str] = None):
        tasks[name] = {"desc": desc, "cmds": cmds, "category": cat or _categorize(name)}

    # 1. package.json
    pkg_json = root / "package.json"
    if pkg_json.is_file():
        inventory["detected_stacks"].append("Node.js/Web")
        inventory["manifests"].append("package.json")
        pm = "pnpm" if (root / "pnpm-lock.yaml").is_file() else "bun" if (root / "bun.lockb").is_file() else "yarn" if (root / "yarn.lock").is_file() else "npm"
        try:
            pkg = json.loads(pkg_json.read_text(encoding="utf-8"))
            scripts = pkg.get("scripts", {})
            for sname, scmd in scripts.items():
                tname = f"web:{sname}" if sname not in ["dev", "build", "test", "lint", "start"] else sname
                add_t(tname, f"Run {sname} script via {pm} ({scmd[:45]})", [f"{pm} run {sname}"])
            if "install" not in tasks:
                add_t("web:install", f"Install dependencies via {pm}", [f"{pm} install"], "ops")
        except json.JSONDecodeError as err:
            sys.stderr.write(f"Warning: Failed to parse package.json: {err}\n")
            add_t("web:install", f"Install dependencies via {pm}", [f"{pm} install"], "ops")

    # 2. Makefile
    makefile = root / "Makefile"
    if makefile.is_file():
        inventory["detected_stacks"].append("Makefile")
        inventory["manifests"].append("Makefile")
        for line in makefile.read_text(encoding="utf-8", errors="ignore").splitlines():
            m = re.match(r"^([a-zA-Z0-9_-]+):.*?##\s*(.*)$", line)
            if m:
                target, desc = m.group(1), m.group(2).strip()
                add_t(f"make:{target}", desc, [f"make {target}"])
            else:
                m2 = re.match(r"^([a-zA-Z0-9_-]+):", line)
                if m2 and not m2.group(1).startswith("."):
                    target = m2.group(1)
                    if target not in ["all", "clean", "default"] and f"make:{target}" not in tasks:
                        add_t(f"make:{target}", f"Execute make target {target}", [f"make {target}"])

    # 3. pubspec.yaml (Flutter)
    pubspec = root / "pubspec.yaml"
    if pubspec.is_file():
        inventory["detected_stacks"].append("Flutter/Dart")
        inventory["manifests"].append("pubspec.yaml")
        add_t("flutter:get", "Install Flutter dependencies", ["flutter pub get"], "ops")
        add_t("flutter:run", "Run Flutter app (debug)", ["flutter run"], "dev")
        if (root / "web").is_dir():
            add_t("flutter:run:web", "Run Flutter on Chrome", ["flutter run -d chrome"], "dev")
            add_t("flutter:build:web", "Build production web release", ["flutter build web --release"], "build")
        if (root / "android").is_dir():
            add_t("flutter:build:apk", "Build release Android APK", ["flutter build apk --release"], "build")
            add_t("flutter:build:appbundle", "Build Android App Bundle", ["flutter build appbundle --release"], "build")
        if (root / "ios").is_dir():
            add_t("flutter:build:ios", "Build release iOS bundle", ["flutter build ios --release"], "build")
        if (root / "linux").is_dir():
            add_t("flutter:run:desktop", "Run Flutter on Linux desktop", ["flutter run -d linux"], "dev")
            add_t("flutter:build:linux", "Build release Linux desktop", ["flutter build linux --release"], "build")
        add_t("flutter:test", "Run Flutter unit & widget tests", ["flutter test"], "test")
        add_t("flutter:analyze", "Analyze Flutter codebase", ["flutter analyze"], "test")
        add_t("flutter:devtools", "Start Dart DevTools server", ["dart devtools"], "debug")
        add_t("flutter:logs", "Stream device logs", ["flutter logs"], "debug")

    # 4. Python
    pyproject, reqs = root / "pyproject.toml", root / "requirements.txt"
    if pyproject.is_file() or reqs.is_file():
        inventory["detected_stacks"].append("Python")
        pm = "poetry" if (root / "poetry.lock").is_file() else "uv" if (root / "uv.lock").is_file() else "pip"
        pcontent = (pyproject.read_text(errors="ignore") if pyproject.is_file() else "") + (reqs.read_text(errors="ignore") if reqs.is_file() else "")
        if "fastapi" in pcontent:
            add_t("py:dev", "Start FastAPI server with reload", ["uvicorn main:app --reload"], "dev")
        elif "django" in pcontent:
            add_t("py:dev", "Start Django development server", ["python3 manage.py runserver"], "dev")
        else:
            add_t("py:run", "Run Python main entrypoint", ["python3 main.py"], "dev")
        sync_cmd = "poetry install" if pm == "poetry" else "uv sync" if pm == "uv" else "pip install -r requirements.txt"
        add_t("py:install", f"Sync dependencies with {pm}", [sync_cmd], "ops")
        add_t("py:test", "Execute pytest suite", ["pytest"], "test")
        add_t("py:lint", "Run ruff / flake8 linter", ["ruff check . || flake8"], "test")

    # 5. Rust & Go
    if (root / "Cargo.toml").is_file():
        inventory["detected_stacks"].append("Rust")
        inventory["manifests"].append("Cargo.toml")
        add_t("rust:check", "Fast compile check", ["cargo check"], "test")
        add_t("rust:build", "Compile release binary", ["cargo build --release"], "build")
        add_t("rust:test", "Execute test suites", ["cargo test"], "test")
        add_t("rust:run", "Run binary target", ["cargo run"], "dev")
    if (root / "go.mod").is_file():
        inventory["detected_stacks"].append("Go")
        inventory["manifests"].append("go.mod")
        add_t("go:build", "Compile Go binary", ["go build -v ./..."], "build")
        add_t("go:test", "Run Go unit tests", ["go test -v ./..."], "test")
        add_t("go:tidy", "Tidy Go module dependencies", ["go mod tidy"], "ops")

    # 6. Docker / Compose
    d_compose = root / "docker-compose.yml" if (root / "docker-compose.yml").is_file() else root / "compose.yaml" if (root / "compose.yaml").is_file() else None
    if d_compose or (root / "Dockerfile").is_file():
        inventory["detected_stacks"].append("Docker")
        if d_compose:
            inventory["manifests"].append(d_compose.name)
            add_t("docker:up", "Start containers via compose", ["docker compose up -d"], "ops")
            add_t("docker:down", "Stop active containers", ["docker compose down"], "ops")
            add_t("docker:logs", "Follow container logs", ["docker compose logs -f"], "debug")
        elif (root / "Dockerfile").is_file():
            inventory["manifests"].append("Dockerfile")
            add_t("docker:build", "Build Docker image", ["docker build -t app:latest ."], "build")

    # 7. scripts/ directory
    scripts_dir = root / "scripts"
    if scripts_dir.is_dir():
        for sf in sorted(scripts_dir.iterdir()):
            if sf.is_file() and sf.suffix in [".sh", ".py", ".mjs", ".js"]:
                prefix = "run" if sf.suffix != ".sh" else "ops"
                cmd = f"bash {sf.relative_to(root)}" if sf.suffix == ".sh" else f"python3 {sf.relative_to(root)}" if sf.suffix == ".py" else f"node {sf.relative_to(root)}"
                add_t(f"{prefix}:{sf.stem}", f"Execute script {sf.name}", [cmd], "scripts")

    return inventory


def detect_stack(root: Path, categories: Optional[List[str]] = None) -> Dict[str, Any]:
    inv = deep_inspect(root)
    filtered = {n: {"desc": it["desc"], "cmds": it["cmds"]} for n, it in inv["tasks"].items() if not categories or it.get("category") in categories}
    if not filtered:
        filtered["default"] = {"desc": "Default task", "cmds": ["echo 'Ready to configure Taskfile.'"]}
    elif "default" not in filtered:
        first = next(iter(filtered.keys()))
        filtered["default"] = {"desc": f"Default task pointing to {first}", "deps": [first]}
    return {"version": "3", "tasks": filtered}


def _get_target_file(path_str: str) -> Path:
    p = Path(path_str).resolve()
    if p.is_dir():
        for c in ["Taskfile.yml", "Taskfile.yaml", "taskfile.yml"]:
            if (p / c).is_file():
                return p / c
        return p / "Taskfile.yml"
    return p


def cmd_inspect(args: argparse.Namespace) -> int:
    root = Path(args.path).resolve()
    inv = deep_inspect(root)
    if args.json:
        print(json.dumps(inv, indent=2))
        return 0
    print(f"\nCodebase Inspection for: {root}\nDetected Stacks: {', '.join(inv['detected_stacks']) or 'None'}\nManifests Found: {', '.join(inv['manifests']) or 'None'}\n")
    print(f"{'CATEGORY':<10} | {'TASK NAME':<26} | {'DESCRIPTION'}\n" + "-" * 75)
    for name, item in sorted(inv["tasks"].items(), key=lambda x: (x[1].get("category", ""), x[0])):
        print(f"{item.get('category', 'other'):<10} | {name:<26} | {item.get('desc', '')}")
    print(f"\nTotal tasks discovered: {len(inv['tasks'])}")
    return 0


def cmd_init(args: argparse.Namespace) -> int:
    root = Path(args.path).resolve()
    target = root / "Taskfile.yml"
    if target.exists() and not args.force:
        print(f"Error: {target} already exists. Use --force to overwrite.", file=sys.stderr)
        return 1
    cats = [c.strip() for c in args.categories.split(",")] if args.categories else None
    config = detect_stack(root, categories=None if args.all else cats)
    target.write_text(_dump_yaml(config), encoding="utf-8")
    print(f"Created {target} with {len(config['tasks'])} tasks.")
    return 0


def cmd_list(args: argparse.Namespace) -> int:
    target = _get_target_file(args.file)
    if not target.is_file():
        print(f"Taskfile not found at {target}", file=sys.stderr)
        return 1
    tasks = _load_yaml(target.read_text(encoding="utf-8")).get("tasks", {})
    if args.json:
        print(json.dumps(tasks, indent=2))
        return 0
    print(f"Tasks in {target.name}:")
    for name, spec in sorted(tasks.items()):
        print(f"  * {name:<26} : {spec.get('desc', '(no description)')}")
    return 0


def cmd_get(args: argparse.Namespace) -> int:
    target = _get_target_file(args.file)
    if not target.is_file():
        print(f"Taskfile not found at {target}", file=sys.stderr)
        return 1
    task = _load_yaml(target.read_text(encoding="utf-8")).get("tasks", {}).get(args.task)
    if not task:
        print(f"Task '{args.task}' not found.", file=sys.stderr)
        return 1
    print(json.dumps({args.task: task}, indent=2))
    return 0


def cmd_add(args: argparse.Namespace) -> int:
    target = _get_target_file(args.file)
    data = _load_yaml(target.read_text(encoding="utf-8")) if target.is_file() else {"version": "3", "tasks": {}}
    tasks = data.setdefault("tasks", {})
    if args.name in tasks and not args.force:
        print(f"Task '{args.name}' already exists. Use --force to replace.", file=sys.stderr)
        return 1
    tdef: Dict[str, Any] = {"cmds": args.cmd or []}
    if args.desc:
        tdef["desc"] = args.desc
    if args.deps:
        tdef["deps"] = args.deps
    if args.silent:
        tdef["silent"] = True
    if args.internal:
        tdef["internal"] = True
    tasks[args.name] = tdef
    target.write_text(_dump_yaml(data), encoding="utf-8")
    print(f"Added task '{args.name}' to {target}.")
    return 0


def cmd_delete(args: argparse.Namespace) -> int:
    target = _get_target_file(args.file)
    if not target.is_file():
        print(f"Taskfile not found at {target}", file=sys.stderr)
        return 1
    data = _load_yaml(target.read_text(encoding="utf-8"))
    tasks = data.get("tasks", {})
    if args.task not in tasks:
        print(f"Task '{args.task}' not found.", file=sys.stderr)
        return 1
    del tasks[args.task]
    target.write_text(_dump_yaml(data), encoding="utf-8")
    print(f"Deleted task '{args.task}' from {target}.")
    return 0


def cmd_validate(args: argparse.Namespace) -> int:
    target = _get_target_file(args.file)
    if not target.is_file():
        print(f"Validation failed: file not found at {target}", file=sys.stderr)
        return 1
    try:
        data = _load_yaml(target.read_text(encoding="utf-8"))
        if not isinstance(data, dict):
            raise ValueError("Taskfile root must be a mapping/dict")
        tasks = data.get("tasks")
        if not isinstance(tasks, dict):
            raise ValueError("'tasks' section missing or not a mapping")
        for k, v in tasks.items():
            if not isinstance(v, dict):
                raise ValueError(f"Task '{k}' configuration must be a mapping")
        print(f"Taskfile {target.name} is valid. ({len(tasks)} tasks)")
        return 0
    except (ValueError, KeyError) as err:
        sys.stderr.write(f"Validation error: {err}\n")
        return 1


def main() -> int:
    p = argparse.ArgumentParser(description="Zero-token Taskfile v3 engine.")
    sub = p.add_subparsers(dest="action", required=True)

    p_insp = sub.add_parser("inspect", help="Deep inspect codebase and list potential tasks")
    p_insp.add_argument("path", nargs="?", default=".", help="Project root (default: .)")
    p_insp.add_argument("--json", action="store_true", help="Output JSON format")
    p_insp.set_defaults(func=cmd_inspect)

    p_init = sub.add_parser("init", help="Detect codebase and generate Taskfile.yml")
    p_init.add_argument("path", nargs="?", default=".", help="Project root (default: .)")
    p_init.add_argument("--force", "-f", action="store_true", help="Overwrite existing Taskfile")
    p_init.add_argument("--all", action="store_true", help="Include all discovered tasks")
    p_init.add_argument("--categories", help="Comma-separated categories (dev,build,test,debug,ops,scripts)")
    p_init.set_defaults(func=cmd_init)

    p_list = sub.add_parser("list", help="List tasks in Taskfile")
    p_list.add_argument("--file", "-f", default=".", help="Taskfile or directory")
    p_list.add_argument("--json", action="store_true", help="Output JSON format")
    p_list.set_defaults(func=cmd_list)

    p_get = sub.add_parser("get", help="Get a specific task definition")
    p_get.add_argument("task", help="Name of the task")
    p_get.add_argument("--file", "-f", default=".", help="Taskfile or directory")
    p_get.set_defaults(func=cmd_get)

    p_add = sub.add_parser("add", help="Add or update a task")
    p_add.add_argument("name", help="Task name")
    p_add.add_argument("--cmd", "-c", action="append", help="Command(s) to execute")
    p_add.add_argument("--desc", "-d", help="Task description")
    p_add.add_argument("--deps", action="append", help="Dependencies")
    p_add.add_argument("--silent", action="store_true", help="Run silently")
    p_add.add_argument("--internal", action="store_true", help="Mark internal")
    p_add.add_argument("--force", action="store_true", help="Overwrite if exists")
    p_add.add_argument("--file", "-f", default=".", help="Taskfile or directory")
    p_add.set_defaults(func=cmd_add)

    p_del = sub.add_parser("delete", help="Delete a task")
    p_del.add_argument("task", help="Task name")
    p_del.add_argument("--file", "-f", default=".", help="Taskfile or directory")
    p_del.set_defaults(func=cmd_delete)

    p_val = sub.add_parser("validate", help="Validate Taskfile structure")
    p_val.add_argument("--file", "-f", default=".", help="Taskfile or directory")
    p_val.set_defaults(func=cmd_validate)

    args = p.parse_args()
    return args.func(args)


if __name__ == "__main__":
    sys.exit(main())
