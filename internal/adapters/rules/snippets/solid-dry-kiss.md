---
trigger: model_decision
description: "Apply when designing new modules, interfaces, or refactors to balance SOLID, DRY, and KISS without over-engineering."
---
# SOLID, DRY, and KISS (Pragmatic)

- **SRP:** Give each file and type one clear reason to change; keep Go files under 300 lines.
- **DIP:** Depend on small interfaces at package boundaries (ports) rather than concrete adapters.
- **DRY without premature coupling:** Duplicate a tiny snippet once before inventing a shared abstraction.
- **KISS:** Choose boring, standard-library solutions over speculative frameworks or generic layers.
