# E2E Diagnostics & Auto-Heal Flow

```mermaid
sequenceDiagram
    autonumber
    participant D as DynamicTester
    participant E2E as E2E Web Diagnostics
    participant CB as Circuit Breaker State
    participant H as Auto-Heal Orchestrator
    participant User as Human Operator

    D->>E2E: Execute test suite on target_url
    E2E->>E2E: Inspect preflight, visual, network, console, storage
    E2E-->>D: Return E2EWebDiagnosticsReport (PASS | FAIL | BLOCKED)

    alt verdict == FAIL or BLOCKED
        D->>CB: Record run & check circuit state
        alt current_attempt < 3 and current_turn < 10
            CB-->>H: Circuit CLOSED: Formulate hypothesis
            H->>CB: Push hypothesis (attempt N) & transition HALF_OPEN
            H->>D: Apply proposed fix & re-run diagnostics
        else attempts >= 3 or turns exhausted
            CB-->>CB: Trip circuit to OPEN
            CB->>User: Escalate to ESCALATED_TO_HUMAN
        end
    else verdict == PASS
        D->>CB: Mark cycle RESOLVED & hypothesis VERIFIED_SUCCESS
    end
```
