#!/usr/bin/env python3
"""Deterministic rules for code quality: Recipe Pipeline (ROP) and Magic Literals."""
import ast
from pathlib import Path
import re
import sys
import textwrap


def _strip_comments_and_strings(content: str) -> list[str]:
    # Strip multiline block comments preserving line positions
    joined = re.sub(r'/\*.*?\*/', lambda m: "\n" * m.group(0).count("\n"), content, flags=re.DOTALL)
    cleaned = []
    for line in joined.splitlines():
        code = line.split("//")[0].split("#")[0]
        cleaned.append(code)
    return cleaned


def check_recipe_pipeline(filepath: str, content: str) -> list[str]:
    norm = filepath.replace("\\", "/").lower()
    if any(k in norm for k in ("test", "spec", "fixture", "mock")):
        return []
    if not any(k in norm for k in ("usecase", "use_case", "use-case", "interactor")):
        return []

    ext = Path(filepath).suffix.lower()
    violations: list[str] = []

    if ext in {".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs"}:
        cleaned_lines = _strip_comments_and_strings(content)
        for idx, line in enumerate(cleaned_lines, 1):
            if re.search(r'\b(try\s*\{|catch\s*(\([^)]*\))?\s*\{)', line):
                violations.append(f"Recipe Pipeline Violation: Use-cases must not use try/catch (use Result/Either ROP instead) at line {idx}")
            if re.search(r'\bthrow\b', line):
                violations.append(f"Recipe Pipeline Violation: Use-cases must not use throw (return Failure/Err instead) at line {idx}")

        # Control-flow nesting depth check (max depth 2)
        brace_depth = 0
        control_stack: list[int] = []
        pending_control = False

        for idx, line in enumerate(cleaned_lines, 1):
            no_str = re.sub(r'([\'"`]).*?\1', '', line)
            if re.search(r'\b(if|for|while|switch)\b\s*\(', no_str):
                pending_control = True

            for ch in no_str:
                if ch == '{':
                    brace_depth += 1
                    if pending_control:
                        control_stack.append(brace_depth)
                        pending_control = False
                        if len(control_stack) > 2:
                            violations.append(f"Recipe Pipeline Violation: Nesting depth {len(control_stack)} > 2 at line {idx}")
                elif ch == '}':
                    while control_stack and control_stack[-1] == brace_depth:
                        control_stack.pop()
                    brace_depth = max(0, brace_depth - 1)

            if ';' in no_str and '{' not in no_str:
                pending_control = False

    elif ext == ".py":
        dedented = textwrap.dedent(content)
        try:
            tree = ast.parse(dedented)
        except Exception as err:
            sys.stderr.write(f"ast.parse notice in recipe check: {err}\n")
            tree = None

        if tree is not None:
            for node in ast.walk(tree):
                if isinstance(node, ast.Try):
                    violations.append(f"Recipe Pipeline Violation: Use-cases must not use try/except (use Result/Either ROP instead) at line {node.lineno}")
                elif isinstance(node, ast.Raise):
                    violations.append(f"Recipe Pipeline Violation: Use-cases must not use raise (return Failure instead) at line {node.lineno}")

            class NestingVisitor(ast.NodeVisitor):
                def __init__(self):
                    self.depth = 0
                    self.violations: list[str] = []

                def visit_FunctionDef(self, node):
                    prev = self.depth
                    self.depth = 0
                    self.generic_visit(node)
                    self.depth = prev

                def visit_AsyncFunctionDef(self, node):
                    prev = self.depth
                    self.depth = 0
                    self.generic_visit(node)
                    self.depth = prev

                def visit_If(self, node):
                    self._visit_control(node)

                def visit_For(self, node):
                    self._visit_control(node)

                def visit_AsyncFor(self, node):
                    self._visit_control(node)

                def visit_While(self, node):
                    self._visit_control(node)

                def _visit_control(self, node):
                    self.depth += 1
                    if self.depth > 2:
                        self.violations.append(f"Recipe Pipeline Violation: Nesting depth {self.depth} > 2 at line {node.lineno}")
                    for stmt in node.body:
                        self.visit(stmt)
                    if isinstance(node, ast.If):
                        curr = node
                        while curr.orelse:
                            if len(curr.orelse) == 1 and isinstance(curr.orelse[0], ast.If):
                                curr = curr.orelse[0]
                                for stmt in curr.body:
                                    self.visit(stmt)
                            else:
                                for stmt in curr.orelse:
                                    self.visit(stmt)
                                break
                    self.depth -= 1

            visitor = NestingVisitor()
            visitor.visit(tree)
            violations.extend(visitor.violations)
        else:
            # Fallback regex scan when syntax/ast cannot parse
            for idx, line in enumerate(dedented.splitlines(), 1):
                clean = line.split("#")[0].strip()
                if re.match(r'^(?:try\s*:|except\b)', clean):
                    violations.append(f"Recipe Pipeline Violation: Use-cases must not use try/except (use Result/Either ROP instead) at line {idx}")
                if re.search(r'\braise\b', clean):
                    violations.append(f"Recipe Pipeline Violation: Use-cases must not use raise (return Failure instead) at line {idx}")

    return violations


def check_magic_literals(filepath: str, content: str) -> list[str]:
    norm = filepath.replace("\\", "/").lower()
    ignore_keywords = (
        "test", "spec", "mock", "fixture",
        "constant", "consts",
        "type", "types", "interface",
        "model", "schema", "entity",
        "value_object", "valueobject"
    )
    if any(k in norm for k in ignore_keywords) or re.search(r'(?:^|[_\-/])vo(?:[_\-./]|$)', norm) or norm.endswith(".d.ts"):
        return []

    is_controller_file = any(k in norm for k in ("controller", "route", "router", "endpoint", "api", "status", "http"))

    def is_status_line(line_text: str) -> bool:
        lt = line_text.lower()
        return is_controller_file or any(k in lt for k in ("status", "http", "code", "res.", "response.", "req.", "request."))

    findings: list[str] = []
    ext = Path(filepath).suffix.lower()

    if ext == ".py":
        dedented = textwrap.dedent(content)
        try:
            tree = ast.parse(dedented)
        except Exception as err:
            sys.stderr.write(f"ast.parse notice in magic literal check: {err}\n")
            tree = None

        if tree is not None:
            raw_lines = dedented.splitlines()

            def eval_node_literal(expr: ast.AST, lineno: int) -> str | None:
                line_str = raw_lines[lineno - 1] if 0 <= lineno - 1 < len(raw_lines) else ""
                if isinstance(expr, ast.Constant):
                    val = expr.value
                    if isinstance(val, bool):
                        return None
                    if isinstance(val, str) and val != "":
                        return f"Magic string literal '{val}' in comparison at line {lineno}"
                    if isinstance(val, (int, float)):
                        if val in (0, 1, -1, 0.0, 1.0, -1.0):
                            return None
                        if (100 <= val <= 599) and is_status_line(line_str):
                            return None
                        return f"Magic number literal '{val}' in comparison at line {lineno}"
                elif isinstance(expr, ast.UnaryOp) and isinstance(expr.op, ast.USub) and isinstance(expr.operand, ast.Constant):
                    val = expr.operand.value
                    if isinstance(val, (int, float)) and not isinstance(val, bool):
                        num = -val
                        if num in (0, 1, -1, 0.0, 1.0, -1.0):
                            return None
                        if (100 <= num <= 599) and is_status_line(line_str):
                            return None
                        return f"Magic number literal '{num}' in comparison at line {lineno}"
                return None

            for node in ast.walk(tree):
                if isinstance(node, ast.Compare):
                    operands = [node.left] + node.comparators
                    for op in operands:
                        msg = eval_node_literal(op, node.lineno)
                        if msg:
                            findings.append(msg)
            return findings

    # TS/JS and general regex matcher
    cleaned_lines = _strip_comments_and_strings(content)
    str_pat = re.compile(r'(?:[a-zA-Z_$][\w.$]*\s*(?:===|!==|==|!=)\s*(["\'])(.*?)\1|(["\'])(.*?)\3\s*(?:===|!==|==|!=)\s*[a-zA-Z_$][\w.$]*)')
    num_pat = re.compile(r'(?:(?<![\w.$])([a-zA-Z_$][\w.$]*)\s*(?:===|!==|==|!=|<=|>=|<|>)\s*(-?\d+(?:\.\d+)?)(?![\w.$])|(?<![\w.$])(-?\d+(?:\.\d+)?)\s*(?:===|!==|==|!=|<=|>=|<|>)\s*([a-zA-Z_$][\w.$]*)(?![\w.$]))')

    for idx, line in enumerate(cleaned_lines, 1):
        if not line.strip():
            continue
        line_has_status = is_status_line(line)

        # Magic strings
        for match in str_pat.finditer(line):
            s = match.group(2) if match.group(2) is not None else match.group(4)
            if s and s not in ("true", "false", "null", "undefined"):
                findings.append(f"Magic string literal '{s}' in comparison at line {idx}")

        # Magic numbers
        for match in num_pat.finditer(line):
            num_str = match.group(2) if match.group(2) is not None else match.group(3)
            if num_str:
                val = float(num_str) if '.' in num_str else int(num_str)
                if val in (0, 1, -1, 0.0, 1.0, -1.0):
                    continue
                if (100 <= val <= 599) and line_has_status:
                    continue
                findings.append(f"Magic number literal '{num_str}' in comparison at line {idx}")

    return findings
