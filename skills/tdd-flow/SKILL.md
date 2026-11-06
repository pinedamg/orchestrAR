---
name: tdd-flow
description: >-
  Master runbook for stack-agnostic Red-Green-Refactor cycles.
  Includes Menu-Driven TDD (human test approval) and Hermetic Mocks (zero network in unit tests).
---

# TDD Flow Skill (Stack-Agnostic)

## 1. Automatic Testing Stack Detection

Before running tests, the agent must detect the current project's stack:

1. Check for root configuration files:
   - `package.json` (Node/JS/TS)
   - `Gemfile` or `Rakefile` (Ruby)
   - `pyproject.toml` or `setup.py` (Python)
   - `pubspec.yaml` (Flutter/Dart)
   - `go.mod` (Go)
   - `Cargo.toml` (Rust)
   - `build.gradle` or `pom.xml` (Java/Kotlin)
2. Inspect available test scripts.
3. Run the project's native test command. If ambiguous, ask the user.

## 2. Menu-Driven TDD (Human Approval)

**STRICT RULE**: The agent must NOT write test code directly without prior scope alignment when operating in interactive Menu-Driven mode.

### Protocol

1. **Propose Test Titles**: Present ONLY a concise list of proposed test names/behaviors.
2. **Await Approval**: The user approves, strikes, or refines items.
3. **Encode Tests**: Only after explicit approval does the agent implement the approved test cases.
4. **Verify RED**: Run the test suite and confirm the new tests fail (RED state).
5. **Implement GREEN**: Delegate to `modular-coder` to write the minimal cohesive code required to pass the tests.

## 3. Agnostic Hermetic Mocks (Zero Network in Unit Tests)

**STRICT RULE**: Unit tests must NEVER make live network requests.

### Protocol

1. **Detect the stack** (see Section 1).
2. **Configure the native network interceptor** for the detected framework (e.g., WebMock, MSW, unittest.mock).
3. **Verify** that network blocking is active before executing the suite.
4. Use local fixtures, cassettes, or deterministic stubs whenever external payloads are needed.

## 3.5. BDD Format (Behavior-Driven Development)

**RULE**: Acceptance criteria should be expressed in BDD format whenever the feature involves domain workflows:

### Mandatory Structure

```
Given [precondition / initial context]
When [user action or domain event]
Then [expected observable outcome]
```

### Example

```
Given an authenticated user with balance > 0
When the user clicks the "Purchase" button
Then the account balance decreases by the item price
  And a timestamped receipt is generated
```

### When to Use BDD
- Features with complex domain rules
- Flows involving payments, permissions, or state machines
- Whenever explicitly requested by the user

### When NOT to Use BDD
- Internal refactors with zero behavior change
- Pure CSS or layout adjustments
- Configuration updates

## 3.8. Transactional Concurrency Tests

**TRIGGER**: Features that mutate finite shared resources: `balance`, `stock`, `payment`, `reservation`, `coupon`, `order`, or `wallet`.

### Golden Rule: Conservation Invariant Equation
Every concurrency test must assert that **the total sum of resources remains strictly conserved**:
```text
assert initial_resource == final_resource + sum_of_successful_mutations
```
If 10 concurrent requests compete for 1 item in stock, exactly 1 must succeed and 9 must fail cleanly; final stock must never drop below zero.

### Precompiled Agnostic Templates

#### Node / TypeScript (Promise.all)
```ts
const initialStock = 1;
const results = await Promise.allSettled(
  Array.from({ length: 10 }).map(() => orderService.purchase(itemId, 1))
);
const successful = results.filter(r => r.status === "fulfilled").length;
const currentStock = await getItemStock(itemId);

expect(successful).toBe(1);
expect(currentStock).toBe(0);
```

#### Ruby (Threads)
```ruby
initial_balance = account.balance
threads = 10.times.map do
  Thread.new { AccountService.withdraw(account.id, 10) }
end
threads.each(&:join)
account.reload

assert_equal initial_balance, account.balance + total_withdrawn
assert account.balance >= 0, "Race condition: balance fell below zero"
```

#### Python (ThreadPoolExecutor)
```python
with concurrent.futures.ThreadPoolExecutor(max_workers=10) as executor:
    futures = [executor.submit(deduct_stock, item_id, 1) for _ in range(10)]
    results = [f.result() for f in futures if not f.exception()]

assert len(results) == initial_stock
assert get_stock(item_id) == 0
```

## 4. Token-Optimized Execution

Always prefix test commands with `rtk proxy` when available to minimize CLI token overhead.
