#!/usr/bin/env python3
"""
Autonomous Error Diagnostic & Self-Learning Memory Tool (2026 Edition)
Integrates local pattern memory (.agents/memory/error_patterns.json)
and provides quick resolution matching for agents.

Usage:
  # Check if an error matches known patterns:
  python3 auto_heal.py match --error "RuboCop Layout/SpaceInsideArrayLiteralBrackets"
  python3 auto_heal.py match --stdin < error.log

  # Record a newly verified fix to memory:
  python3 auto_heal.py record --signature "..." --cause "..." --resolution "..." --project "..."
"""

import os
import sys
import json
import datetime
import fcntl
from pathlib import Path

USER_MEMORY = Path.home() / ".agents/memory/error_patterns.json"
REPO_MEMORY = Path(__file__).resolve().parent.parent / "memory/error_patterns.json"
DEFAULT_MEMORY = USER_MEMORY if USER_MEMORY.exists() else (REPO_MEMORY if REPO_MEMORY.exists() else USER_MEMORY)
MEMORY_PATH = Path(os.environ.get("AGENTS_MEMORY_PATH", str(DEFAULT_MEMORY)))


def prune_stale_patterns(data: list, max_days: int = 30) -> tuple[list, int]:
    today = datetime.date.today()
    kept = []
    pruned_count = 0
    for item in data:
        if item.get("pinned", False) is True:
            kept.append(item)
            continue
        last_seen_raw = item.get("last_seen")
        if not last_seen_raw:
            kept.append(item)
            continue
        try:
            seen_date = datetime.date.fromisoformat(str(last_seen_raw))
            if (today - seen_date).days <= max_days:
                kept.append(item)
            else:
                pruned_count += 1
        except Exception as err:
            sys.stderr.write(f"Invalid last_seen date '{last_seen_raw}': {err}\n")
            kept.append(item)
    return kept, pruned_count


def load_memory() -> list:
    target = MEMORY_PATH
    if not target.exists():
        if REPO_MEMORY.exists():
            target = REPO_MEMORY
        else:
            return []
    try:
        with open(target, "r", encoding="utf-8") as f:
            fcntl.flock(f, fcntl.LOCK_SH)
            content = f.read()
            fcntl.flock(f, fcntl.LOCK_UN)
        data = json.loads(content) if content.strip() else []
        pruned_data, count = prune_stale_patterns(data)
        if count > 0:
            save_memory(pruned_data)
            sys.stderr.write(f"🧹 [auto_heal] Pruned {count} stale error patterns (>30 days).\n")
        return pruned_data
    except Exception as err:
        sys.stderr.write(f"Warning: load_memory error: {err}\n")
        return []


def save_memory(data: list):
    dest = MEMORY_PATH
    if not os.environ.get("AGENTS_MEMORY_PATH") and dest == REPO_MEMORY:
        dest = USER_MEMORY

    try:
        dest.parent.mkdir(parents=True, exist_ok=True)
    except OSError as err:
        sys.stderr.write(f"Warning: save_memory mkdir fallback: {err}\n")
        dest = REPO_MEMORY
        dest.parent.mkdir(parents=True, exist_ok=True)
    try:
        mode = "r+b" if dest.exists() else "a+b"
        with open(dest, mode) as f:
            fcntl.flock(f, fcntl.LOCK_EX)
            try:
                f.seek(0)
                f.truncate(0)
                encoded = json.dumps(data, indent=2).encode("utf-8")
                f.write(encoded)
                f.flush()
            finally:
                fcntl.flock(f, fcntl.LOCK_UN)
    except Exception as err:
        sys.stderr.write(f"Warning: save_memory error: {err}\n")


def filter_noise(error_text: str) -> str:
    noise_patterns = ("node_modules/", "vendor/", ".bundle/", "site-packages/")
    filtered_lines = []
    prev_line = None
    for line in error_text.splitlines():
        if any(pat in line for pat in noise_patterns):
            continue
        if line == prev_line:
            continue
        filtered_lines.append(line)
        prev_line = line
        if len(filtered_lines) >= 30:
            break
    return "\n".join(filtered_lines)


def get_resolutions_for_error(error_text: str) -> list[str]:
    error_text = filter_noise(error_text)
    patterns = load_memory()
    matched_resolutions = []

    for item in patterns:
        sig = item.get("signature", "")
        if sig and (sig.lower() in error_text.lower() or (len(error_text.strip()) >= 5 and error_text.lower() in sig.lower())):
            item_id = item.get("id", "ERR")
            res = item.get("resolution", "")
            matched_resolutions.append(f"[ID: {item_id}] {res}")

    return matched_resolutions


def match_error(error_text: str, exit_on_complete: bool = True):
    error_text = filter_noise(error_text)
    patterns = load_memory()
    matches = []
    updated = False

    for item in patterns:
        sig = item.get("signature", "")
        # Substring or bidirectional match
        if sig and (sig.lower() in error_text.lower() or (len(error_text.strip()) >= 5 and error_text.lower() in sig.lower())):
            item["last_seen"] = datetime.date.today().isoformat()
            matches.append(item)
            updated = True

    if updated:
        save_memory(patterns)

    # ModernBERT semantic match fallback if substring failed
    if not matches and os.environ.get("ENABLE_MODERNBERT") == "1":
        try:
            import modernbert_engine as mbert
            if mbert.is_available():
                c_vec = mbert.get_embedding(error_text[:2000])
                scored_entries = []
                for item in patterns:
                    text_sig = f"{item.get('signature', '')} {item.get('root_cause', '')}"
                    e_vec = mbert.get_embedding(text_sig)
                    score = mbert.cosine_similarity(c_vec, e_vec)
                    if score >= 0.58:
                        scored_entries.append((item, score))
                scored_entries.sort(key=lambda x: x[1], reverse=True)
                for item, score in scored_entries[:2]:
                    item["last_seen"] = datetime.date.today().isoformat()
                    item["_semantic_score"] = score
                    matches.append(item)
                    updated = True
                if updated:
                    save_memory(patterns)
        except Exception as err:
            sys.stderr.write(f"ModernBERT match notice: {err}\n")

    if matches:
        print("🧠 KNOWN ERROR PATTERNS MATCHED:")
        for m in matches:
            score_tag = f" [ModernBERT: {m.get('_semantic_score', 1.0):.3f}]" if "_semantic_score" in m else ""
            print(f"\n[ID: {m.get('id')}]{score_tag} {m.get('signature')} ({m.get('project', 'global')})")
            print(f"  Root Cause: {m.get('root_cause')}")
            print(f"  👉 RESOLUTION: {m.get('resolution')}")
        if exit_on_complete:
            sys.exit(0)
        return matches
    else:
        print("ℹ️ No exact error match in local memory. Proceed with Hypothesis A/B diagnostic.")
        if exit_on_complete:
            sys.exit(1)
        return []


def record_error(sig: str, cause: str, res: str, project: str = "global", pinned: bool = False):
    patterns = load_memory()
    new_id = f"ERR-{len(patterns) + 1:03d}"
    entry = {
        "id": new_id,
        "signature": sig,
        "project": project,
        "root_cause": cause,
        "resolution": res,
        "verified": True,
        "pinned": pinned,
        "last_seen": datetime.date.today().isoformat()
    }
    patterns.append(entry)
    save_memory(patterns)
    pin_tag = " [PINNED]" if pinned else ""
    print(f"✅ Recorded new resolution pattern {new_id}{pin_tag}: '{sig}'")


def main():
    if len(sys.argv) < 2:
        print("Usage: auto_heal.py [match|record] ...")
        sys.exit(1)

    action = sys.argv[1]

    if action == "match":
        error_text = ""
        if "--stdin" in sys.argv:
            error_text = sys.stdin.read()
        elif "--error" in sys.argv:
            idx = sys.argv.index("--error")
            if idx + 1 < len(sys.argv):
                error_text = sys.argv[idx + 1]

        if not error_text:
            print("Error text required via --error or --stdin.")
            sys.exit(1)

        match_error(error_text)

    elif action == "record":
        import argparse
        parser = argparse.ArgumentParser()
        parser.add_argument("action")
        parser.add_argument("--signature", required=True)
        parser.add_argument("--cause", required=True)
        parser.add_argument("--resolution", required=True)
        parser.add_argument("--project", default="global")
        parser.add_argument("--pinned", action="store_true", default=False)
        args = parser.parse_args()

        record_error(args.signature, args.cause, args.resolution, args.project, args.pinned)

    else:
        print(f"Unknown action: {action}")
        sys.exit(1)


if __name__ == "__main__":
    main()
