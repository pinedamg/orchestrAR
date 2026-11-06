---
name: recipe-architecture
description: >-
  Canonical instructions for the Recipe Pattern (Railway-Oriented Programming),
  Branded Types / Const Dictionaries to eradicate magic literals, and
  Pluggable Architecture (Ports & Adapters + Strategy Registry).
---

# Recipe Architecture (Recipe Pattern & ROP)

Architectural guide and canonical implementation standard for declarative use-cases, strict nominal typing, and decoupled pluggable design.

---

## 1. Recipe Pattern (Railway-Oriented Programming / ROP)

Use-cases represent linear **recipes** where each step is a pure function or orchestrated operation that receives a context and returns a deterministic container `Result<Success, Failure>`.

### Deterministic Rules
1. **Zero Control-Flow Exceptions in Use-Cases**: `try/catch` and `throw` in TS/JS, or `try/except` and `raise` in Python are prohibited inside `use-cases`. Expected domain failures are return values (`Err(Failure)` / `Failure(Error)`).
2. **Nesting Depth <= 2**: Use-cases must not contain nested `if` pyramids or complex loops (`nesting depth <= 2`). Algorithmic complexity belongs in the domain model or dedicated domain services.
3. **Linear Composition (Railway)**: Every flow connects via declarative pipelines using combinators: `andThen` / `and_then`, `map`, `mapErr`, `tap`.
4. **Boundary Exception Sanitization**: Infrastructure exceptions (network, database) are caught and mapped to domain failures inside infrastructure adapters, never inside the use-case.

### Canonical TypeScript Example
```typescript
import { Result, ok, err, pipe } from "@/shared/core/result";
import { UserRepoPort } from "@/application/ports/user-repo.port";
import { UserDTO, RegisterUserCommand } from "@/application/dtos/user.dto";
import { AppError } from "@/domain/errors/app-error";

export const registerUserUseCase = (repo: UserRepoPort) => 
  (cmd: RegisterUserCommand): Promise<Result<UserDTO, AppError>> =>
    pipe(
      validateCommand(cmd),
      andThen(validated => repo.findByEmail(validated.email)),
      andThen(ensureNotExists),
      andThen(validated => repo.create(validated)),
      map(user => toUserDTO(user))
    );
```

### Canonical Python Example
```python
from __future__ import annotations
from typing import Callable
from domain.result import Result, Success, Failure
from domain.errors import DomainError
from application.ports.user_repo import UserRepositoryPort
from application.dtos import CreateUserCommand, UserDTO

def make_create_user_use_case(
    repo: UserRepositoryPort,
) -> Callable[[CreateUserCommand], Result[UserDTO, DomainError]]:
    def execute(cmd: CreateUserCommand) -> Result[UserDTO, DomainError]:
        return (
            validate_command(cmd)
            .and_then(lambda valid_cmd: repo.find_by_email(valid_cmd.email))
            .and_then(ensure_user_does_not_exist)
            .and_then(lambda valid_cmd: repo.save(valid_cmd))
            .map(to_user_dto)
        )
    return execute
```

---

## 2. Branded Types & Const Dictionaries (Zero Magic Literals)

Comparing or assigning raw magic strings or numbers in business logic (`status === 'PAID'`, `retries > 3`) is strictly prohibited.

### Principles
- **Branded Types**: Nominally tagged primitive types that prevent accidental assignment of arbitrary strings.
- **Const Dictionaries / Enums**: Immutable frozen dictionaries (`as const` in TS, `Enum` / `StrEnum` in Python).
- **Mathematical Neutrals**: Only neutral literals are permitted: `0`, `1`, `-1`, `true`, `false`, `null`, `undefined`, `None`.
- **HTTP Status Codes**: Reserved exclusively for controllers and HTTP transport layers.

### TypeScript Example (Branded Types & Const Dictionaries)
```typescript
// Branded nominal identifier
export type UserId = string & { readonly __brand: unique symbol };
export const UserId = (id: string): UserId => id as UserId;

// Const dictionary for states
export const OrderStatus = {
  PENDING: "PENDING",
  PAID: "PAID",
  CANCELLED: "CANCELLED",
} as const;
export type OrderStatus = (typeof OrderStatus)[keyof typeof OrderStatus];

// Valid usage
if (order.status === OrderStatus.PAID) {
  // Guaranteed by nominal type and canonical dictionary
}
```

### Python Example (StrEnum & NewType)
```python
from enum import StrEnum
from typing import NewType

UserId = NewType("UserId", str)

class OrderStatus(StrEnum):
    PENDING = "PENDING"
    PAID = "PAID"
    CANCELLED = "CANCELLED"

# Valid usage
if order.status == OrderStatus.PAID:
    process_paid_order(order)
```

---

## 3. Pluggable Architecture (Ports & Adapters + Strategy Registry)

The domain core and application layer remain completely agnostic to infrastructure details and third-party providers.

### Components
1. **Ports (Interfaces)**: Abstract contracts defined in the application or domain layer (e.g. `PaymentGatewayPort`, `NotificationPort`).
2. **Adapters**: Concrete implementations in infrastructure (e.g. `StripeAdapter`, `MercadoPagoAdapter`).
3. **Strategy Registry**: Dynamic registry that decouples provider selection from the use-case, enabling runtime plugin registration without modifying the core (Open/Closed Principle).

### Architectural Diagram
```mermaid
flowchart LR
    Client[Controller / Endpoint] --> UseCase[Recipe UseCase]
    UseCase --> Port[PaymentGatewayPort]
    UseCase --> Registry[GatewayStrategyRegistry]
    Registry -.-> Stripe[StripeAdapter]
    Registry -.-> MP[MercadoPagoAdapter]
    Stripe --> Port
    MP --> Port
```

### Strategy Registry Example (TypeScript)
```typescript
export interface PaymentGatewayPort {
  charge(amountCents: number, currency: string): Promise<Result<string, DomainError>>;
}

export class PaymentStrategyRegistry {
  private static strategies = new Map<string, PaymentGatewayPort>();

  static register(provider: string, strategy: PaymentGatewayPort): void {
    this.strategies.set(provider.toLowerCase(), strategy);
  }

  static get(provider: string): Result<PaymentGatewayPort, DomainError> {
    const strategy = this.strategies.get(provider.toLowerCase());
    if (!strategy) {
      return err(new DomainError(`Unsupported payment provider: ${provider}`));
    }
    return ok(strategy);
  }
}
```

### Implementation Protocol
1. Define the port in `domain/ports/` or `application/ports/`.
2. Implement the isolated adapter in `infrastructure/adapters/`.
3. Register the adapter in the Strategy Registry during module bootstrap / DI container initialization.
4. The use-case resolves the strategy from the Registry and executes the linear ROP pipeline.
