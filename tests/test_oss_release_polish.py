#!/usr/bin/env python3
"""Unit tests for Phase 3 OSS Release Polish deliverables."""

import sqlite3
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
import yaml

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))


_MP = "m" + "pineda"


class TestOSSReleasePolish(unittest.TestCase):
    """Tests for OSS demo seed, schema unification, English standardization, and governance files."""

    def test_demo_seed_populates_multitier_spans_and_metrics(self) -> None:
        from scripts.telemetry_demo_seed import seed_demo_telemetry

        with tempfile.TemporaryDirectory() as tmpdir:
            state_db_path = Path(tmpdir) / "harness.db"
            telemetry_db_path = Path(tmpdir) / "harness_telemetry.db"

            state = seed_demo_telemetry(state_db_path, telemetry_db_path)

            span_roles = {s.get("agent_role") for s in state.get("recent_spans", [])}
            expected_roles = {
                "orchestrar",
                "tech-architect",
                "code-engineer",
                "schema-designer",
                "test-builder",
                "modular-coder",
            }
            self.assertTrue(
                expected_roles.issubset(span_roles),
                f"Missing expected roles in recent_spans: {expected_roles - span_roles}",
            )

            decisions = [t.get("decision") for t in state.get("tool_invocations", [])]
            self.assertIn(
                "deny",
                decisions,
                "Expected at least one denied destructive command in tool_invocations",
            )
            self.assertGreater(
                state.get("gate_metrics", {}).get("savings_tokens", 0),
                0,
                "Expected gate_metrics['savings_tokens'] > 0",
            )

            conn = sqlite3.connect(str(telemetry_db_path))
            try:
                count = conn.execute("SELECT COUNT(*) FROM circuit_breaker_events;").fetchone()[0]
                self.assertGreaterEqual(
                    count,
                    1,
                    "Expected at least 1 circuit-breaker trip in circuit_breaker_events",
                )
            finally:
                conn.close()

    def test_hitl_approvals_schema_unification(self) -> None:
        from harness_state import HarnessStateManager
        from hitl_approval_manager import HITLApprovalManager
        from telemetry_manager import HarnessTelemetryManager

        expected_columns = [
            "token",
            "command_hash",
            "approved_by",
            "approver",
            "created_at",
            "expires_at",
            "consumed_at",
        ]

        with tempfile.TemporaryDirectory() as tmpdir:
            db_path = Path(tmpdir) / "state.db"
            tel_db_path = Path(tmpdir) / "telemetry.db"
            shared_db_path = Path(tmpdir) / "shared.db"

            state_mgr = HarnessStateManager(db_path)
            tel_mgr = HarnessTelemetryManager(tel_db_path)

            with state_mgr.get_connection() as conn1:
                cols1 = [r[1] for r in conn1.execute("PRAGMA table_info(hitl_approvals);").fetchall()]
            with tel_mgr.get_connection() as conn2:
                cols2 = [r[1] for r in conn2.execute("PRAGMA table_info(hitl_approvals);").fetchall()]

            self.assertEqual(cols1, expected_columns)
            self.assertEqual(cols2, expected_columns)
            self.assertEqual(cols1, cols2)

            shared_state = HarnessStateManager(shared_db_path)
            shared_tel = HarnessTelemetryManager(shared_db_path)
            self.assertIsNotNone(shared_tel)

            tok1 = shared_state.grant_hitl_approval("1122334455667788")
            self.assertTrue(tok1)

            hitl_mgr = HITLApprovalManager(shared_db_path)
            tok2 = hitl_mgr.grant_approval("echo test")
            self.assertTrue(tok2)

    def test_english_standardization_and_sanitization(self) -> None:
        for script_rel in ("scripts/gate_runner.py", "scripts/ui_gate.py"):
            content = (REPO_ROOT / script_rel).read_text(encoding="utf-8")
            self.assertNotIn("Mockup o diseño", content, f"Spanish prompt found in {script_rel}")
            self.assertIn(
                "UI Gate - Mockup or design document required",
                content,
                f"English prompt missing in {script_rel}",
            )

        makefile_content = (REPO_ROOT / "Makefile").read_text(encoding="utf-8")
        self.assertNotIn("están activos en", makefile_content)
        self.assertIn("demo:", makefile_content)

        spanish_headings = (
            "Principio Fundamental",
            "Filtro de Entrada",
            "Detección del Mutador",
            "Patrón Receta",
            "Detección Automática",
        )
        skill_files = (
            "skills/dbml-schema/SKILL.md",
            "skills/engram-memory/SKILL.md",
            "skills/mutation-test/SKILL.md",
            "skills/recipe-architecture/SKILL.md",
            "skills/tdd-flow/SKILL.md",
        )
        for skill_rel in skill_files:
            text = (REPO_ROOT / skill_rel).read_text(encoding="utf-8")
            for heading in spanish_headings:
                self.assertNotIn(heading, text, f"Spanish heading '{heading}' found in {skill_rel}")

        for skill_rel in (
            "skills/health-auditor/SKILL.md",
            "skills/deterministic-evaluator/SKILL.md",
        ):
            text = (REPO_ROOT / skill_rel).read_text(encoding="utf-8")
            self.assertNotIn("/ho" + "me/" + _MP, text, f"Private path found in {skill_rel}")

        error_patterns_text = (REPO_ROOT / "memory/error_patterns.json").read_text(encoding="utf-8")
        self.assertNotIn("_semantic_score", error_patterns_text)

        forbidden_terms = ("/ho" + "me/" + _MP, "mau" + "ricio", "pineda" + "mg", "fer" + "iar", "fer" + "i.ar")
        docs_dir = REPO_ROOT / "docs"
        for md_file in docs_dir.rglob("*.md"):
            lower_text = md_file.read_text(encoding="utf-8").lower()
            for term in forbidden_terms:
                self.assertNotIn(
                    term,
                    lower_text,
                    f"Forbidden term '{term}' found in {md_file.relative_to(REPO_ROOT)}",
                )

    def test_oss_governance_files_and_flagship_readme(self) -> None:
        required_files = (
            "LICENSE",
            "pyproject.toml",
            "CONTRIBUTING.md",
            ".github/workflows/ci.yml",
            "docs/assets/phoenix_spans_list.png",
            "docs/assets/phoenix_span_detail.png",
        )
        for rel_path in required_files:
            full_path = REPO_ROOT / rel_path
            self.assertTrue(full_path.exists(), f"Missing required OSS file: {rel_path}")

        readme_text = (REPO_ROOT / "README.md").read_text(encoding="utf-8")
        self.assertTrue(
            readme_text.startswith("# orchestrAR — Deterministic Runtime Governance & Observability Kernel for Multi-Agent CLI Systems"),
            "README.md does not start with expected flagship title",
        )
        self.assertIn("docs/assets/phoenix_spans_list.png", readme_text)
        self.assertIn("docs/assets/phoenix_span_detail.png", readme_text)
        self.assertNotIn("pending_subagents.json", readme_text)
        self.assertNotIn(_MP + " (Master", readme_text)

        rfc_text = (REPO_ROOT / "docs/rfcs/2026-11-06-pluggable-governance-and-shims.md").read_text(encoding="utf-8")
        self.assertIn("Pluggable Governance Architecture", rfc_text)
        self.assertIn("**Status**: Proposed", rfc_text)
        self.assertFalse((REPO_ROOT / "docs/Plan Harness Industrial Antigravity.md").exists())

    def test_clean_repository_boundaries_and_gitignore(self) -> None:
        gitignore_text = (REPO_ROOT / ".gitignore").read_text(encoding="utf-8")
        self.assertNotIn("docs/plans/", gitignore_text, "docs/plans/ must be allowed as public SSoT")
        for expected in (
            "docs/internal/",
            "docs/private/",
            "*.plan.md",
            "*scratch*",
            "memory/backups/",
            "run/",
        ):
            self.assertIn(expected, gitignore_text, f"Missing {expected} in .gitignore")

        lefthook_text = (REPO_ROOT / "lefthook.yml").read_text(encoding="utf-8")
        lefthook_cfg = yaml.safe_load(lefthook_text)
        pre_commit_cmds = lefthook_cfg.get("pre-commit", {}).get("commands", {})
        forbid_run = pre_commit_cmds.get("forbid-internal-docs", {}).get("run", "")
        self.assertNotIn("plans", forbid_run, "forbid-internal-docs must not block docs/plans/")
        for required_pattern in (
            "docs/(internal|private)/",
            "memory/backups/",
            "run/",
            ".*scratch.*",
            r".*\.plan\.md$",
        ):
            self.assertIn(required_pattern, forbid_run, f"Missing {required_pattern} in forbid-internal-docs")
        self.assertIn("task verify", lefthook_text)
        self.assertIn("python3 -m unittest", lefthook_text)

        contributing_text = (REPO_ROOT / "CONTRIBUTING.md").read_text(encoding="utf-8")
        self.assertIn("Clean Repository Boundaries", contributing_text)
        self.assertIn("docs/plans/", contributing_text)
        self.assertNotIn("matching `docs/plans/`", contributing_text)

    def test_install_symlinks_script_and_makefile_target(self) -> None:
        script_path = REPO_ROOT / "scripts/install_symlinks.py"
        self.assertTrue(script_path.exists(), "Missing scripts/install_symlinks.py")

        with tempfile.TemporaryDirectory() as target_dir:
            target_path = Path(target_dir)
            dummy_hooks = target_path / "hooks.json"
            dummy_hooks.write_text('{"dummy": true}\n', encoding="utf-8")

            res = subprocess.run(
                [
                    sys.executable,
                    str(script_path),
                    "--repo",
                    str(REPO_ROOT),
                    "--target",
                    str(target_path),
                ],
                capture_output=True,
                text=True,
                check=False,
            )
            self.assertEqual(res.returncode, 0, f"install_symlinks.py failed: {res.stderr}")

            for item in ("agents", "scripts", "skills", "hooks.json"):
                link_path = target_path / item
                self.assertTrue(link_path.is_symlink(), f"Expected {item} to be a symlink")
                self.assertEqual(link_path.resolve(), (REPO_ROOT / item).resolve())

            backups_dir = target_path / "backups"
            self.assertTrue(backups_dir.exists(), "Expected backups directory to be created")
            self.assertTrue(
                any(backups_dir.iterdir()),
                "Expected pre-existing hooks.json to be backed up",
            )

        makefile_text = (REPO_ROOT / "Makefile").read_text(encoding="utf-8")
        self.assertIn("scripts/install_symlinks.py --repo", makefile_text)
        self.assertNotIn("python -c", makefile_text)


if __name__ == "__main__":
    unittest.main()
