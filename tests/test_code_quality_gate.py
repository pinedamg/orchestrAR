#!/usr/bin/env python3
"""Tests for recipe pipeline and magic literals deterministic rules in code quality gate."""
import os
import sys
import unittest
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

from code_quality_gate import (
    analyze_code,
    check_magic_literals,
    check_recipe_pipeline,
)


class TestCheckRecipePipeline(unittest.TestCase):
    def test_detects_try_catch_in_ts_js_usecase(self):
        content = """
        export class RegisterUserUseCase {
            async execute(cmd: RegisterUserDTO) {
                try {
                    await this.repo.save(cmd);
                } catch (err) {
                    return Result.fail(err);
                }
            }
        }
        """
        issues = check_recipe_pipeline("src/usecases/register_user.use-case.ts", content)
        self.assertTrue(any("try/catch" in issue.lower() for issue in issues), issues)

    def test_detects_throw_in_ts_js_usecase(self):
        content = """
        export const createOrderUseCase = (repo) => async (cmd) => {
            if (!cmd.id) {
                throw new Error("Missing ID");
            }
            return repo.save(cmd);
        };
        """
        issues = check_recipe_pipeline("src/use-cases/create_order.ts", content)
        self.assertTrue(any("throw" in issue.lower() for issue in issues), issues)

    def test_detects_try_except_in_python_usecase(self):
        content = """
        class ChargeCardUseCase:
            def execute(self, cmd):
                try:
                    self.gateway.charge(cmd.amount)
                except Exception as e:
                    return Failure(str(e))
        """
        issues = check_recipe_pipeline("app/use_cases/charge_card.py", content)
        self.assertTrue(any("try/except" in issue.lower() for issue in issues), issues)

    def test_detects_raise_in_python_usecase(self):
        content = """
        def execute_order_usecase(cmd):
            if cmd.amount <= 0:
                raise ValueError("Amount must be positive")
            return save_order(cmd)
        """
        issues = check_recipe_pipeline("domain/usecases/order_usecase.py", content)
        self.assertTrue(any("raise" in issue.lower() for issue in issues), issues)

    def test_detects_nesting_depth_greater_than_2_in_python_usecase(self):
        content = """
        def execute(cmd):
            if cmd.is_active:
                for item in cmd.items:
                    if item.is_valid:
                        return process(item)
        """
        issues = check_recipe_pipeline("app/use_cases/process_items.py", content)
        self.assertTrue(any("nesting depth" in issue.lower() for issue in issues), issues)

    def test_detects_nesting_depth_greater_than_2_in_ts_usecase(self):
        content = """
        export function execute(cmd: Command) {
            if (cmd.active) {
                for (const item of cmd.items) {
                    if (item.valid) {
                        return process(item);
                    }
                }
            }
        }
        """
        issues = check_recipe_pipeline("src/usecases/process.usecase.ts", content)
        self.assertTrue(any("nesting depth" in issue.lower() for issue in issues), issues)

    def test_allows_nesting_depth_up_to_2(self):
        py_content = """
        def execute(cmd):
            if cmd.is_active:
                for item in cmd.items:
                    item.process()
        """
        ts_content = """
        export function execute(cmd: Command) {
            if (cmd.active) {
                for (const item of cmd.items) {
                    item.process();
                }
            }
        }
        """
        self.assertEqual(check_recipe_pipeline("app/use_cases/sync.py", py_content), [])
        self.assertEqual(check_recipe_pipeline("src/usecases/sync.ts", ts_content), [])

    def test_allows_linear_rop_composition_in_ts(self):
        content = """
        export const createUserUseCase = (repo: UserRepo) => (input: Input) =>
            validateInput(input)
                .andThen(data => repo.findById(data.id))
                .andThen(user => repo.save(user))
                .map(user => toDTO(user));
        """
        issues = check_recipe_pipeline("src/usecases/create_user.use-case.ts", content)
        self.assertEqual(issues, [])

    def test_allows_linear_rop_composition_in_python(self):
        content = """
        def execute_create_user(cmd: CreateUserCommand) -> Result[UserDTO, Error]:
            return (
                validate_input(cmd)
                .and_then(repo.find_by_id)
                .and_then(repo.save)
                .map(to_dto)
            )
        """
        issues = check_recipe_pipeline("domain/use_cases/create_user.py", content)
        self.assertEqual(issues, [])

    def test_ignores_tests_and_fixtures(self):
        py_test_content = """
        def test_order_usecase():
            try:
                raise ValueError("expected error")
            except ValueError:
                pass
        """
        ts_fixture_content = """
        export const fixtureUseCase = () => {
            try {
                throw new Error("mock error");
            } catch (err) {}
        };
        """
        self.assertEqual(check_recipe_pipeline("tests/test_order_usecase.py", py_test_content), [])
        self.assertEqual(check_recipe_pipeline("src/usecases/__fixtures__/dummy.ts", ts_fixture_content), [])
        self.assertEqual(check_recipe_pipeline("tests/spec/order.spec.ts", ts_fixture_content), [])

    def test_ignores_non_usecase_files(self):
        content = """
        class PaymentGateway:
            def charge(self, amount):
                try:
                    return self.api.charge(amount)
                except Exception:
                    raise PaymentError()
        """
        self.assertEqual(check_recipe_pipeline("infrastructure/payment_gateway.py", content), [])


class TestCheckMagicLiterals(unittest.TestCase):
    def test_detects_magic_strings(self):
        ts_content = "const isPaid = status === 'PAID';"
        py_content = "if status == 'PAID':\n    pass"

        ts_issues = check_magic_literals("src/services/billing.ts", ts_content)
        py_issues = check_magic_literals("src/services/billing.py", py_content)

        self.assertTrue(any("magic string" in i.lower() and "paid" in i.lower() for i in ts_issues), ts_issues)
        self.assertTrue(any("magic string" in i.lower() and "paid" in i.lower() for i in py_issues), py_issues)

    def test_detects_magic_numbers(self):
        ts_content = "if (retries > 3) { abort(); }"
        py_content = "if retries > 3:\n    abort()"

        ts_issues = check_magic_literals("src/services/network.ts", ts_content)
        py_issues = check_magic_literals("src/services/network.py", py_content)

        self.assertTrue(any("magic number" in i.lower() and "3" in i for i in ts_issues), ts_issues)
        self.assertTrue(any("magic number" in i.lower() and "3" in i for i in py_issues), py_issues)

    def test_allows_mathematical_neutrals(self):
        content = """
        const isZero = count === 0;
        const isOne = count === 1;
        const isNegOne = count === -1;
        const isTrue = flag === true;
        const isFalse = flag === false;
        const isNull = obj === null;
        """
        issues = check_magic_literals("src/services/counter.ts", content)
        self.assertEqual(issues, [])

        py_content = """
        is_zero = count == 0
        is_one = count == 1
        is_neg_one = count == -1
        is_true = flag is True
        is_false = flag == False
        is_none = obj is None
        """
        py_issues = check_magic_literals("src/services/counter.py", py_content)
        self.assertEqual(py_issues, [])

    def test_allows_http_status_codes_in_status_or_controller(self):
        # In a controller file
        controller_content = "if (response.status === 200 || code === 404) { return; }"
        self.assertEqual(
            check_magic_literals("src/controllers/user_controller.ts", controller_content),
            []
        )

        # In a normal file, but line has status context
        service_with_status_line = "if (res.status === 201) { return res.json(); }"
        self.assertEqual(
            check_magic_literals("src/services/user_service.ts", service_with_status_line),
            []
        )

        # In a normal file WITHOUT status context, magic number should be flagged
        service_plain_number = "if (attempts === 200) { return false; }"
        issues = check_magic_literals("src/services/user_service.ts", service_plain_number)
        self.assertTrue(any("magic number" in i.lower() and "200" in i for i in issues), issues)

    def test_ignores_tests_constants_types_models_vo(self):
        content = "if (status === 'PAID' || retries > 3) {}"
        ignored_paths = [
            "tests/test_billing.py",
            "src/__tests__/billing.spec.ts",
            "src/constants/status.ts",
            "src/types/payment.ts",
            "src/models/user_model.py",
            "domain/vo/order_status.ts",
            "src/value_objects/currency.py",
            "domain/order_vo.py",
        ]
        for path in ignored_paths:
            self.assertEqual(check_magic_literals(path, content), [], f"Should ignore {path}")


class TestAnalyzeCodeIntegration(unittest.TestCase):
    def test_recipe_pipeline_fails_as_violation(self):
        content = """
        export class CreateUserUseCase {
            execute(cmd) {
                throw new Error("Invalid");
            }
        }
        """
        violations, warnings = analyze_code("src/usecases/create_user.ts", "", content)
        self.assertTrue(any("throw" in v.lower() for v in violations), violations)

    def test_magic_literals_as_warning_by_default(self):
        content = "if (status === 'UNPAID') { proceed(); }"
        violations, warnings = analyze_code("src/services/billing.ts", "", content)
        self.assertEqual(violations, [])
        self.assertTrue(any("magic string" in w.lower() for w in warnings), warnings)

    def test_magic_literals_as_violation_when_configured(self):
        content = "if (status === 'UNPAID') { proceed(); }"
        # Programmatic parameter
        violations, warnings = analyze_code("src/services/billing.ts", "", content, strict_magic_literals=True)
        self.assertTrue(any("magic string" in v.lower() for v in violations), violations)

        # Environment variable
        os.environ["MAGIC_LITERALS_AS_VIOLATION"] = "1"
        try:
            violations_env, _ = analyze_code("src/services/billing.ts", "", content)
            self.assertTrue(any("magic string" in v.lower() for v in violations_env), violations_env)
        finally:
            os.environ.pop("MAGIC_LITERALS_AS_VIOLATION", None)


if __name__ == "__main__":
    unittest.main()
