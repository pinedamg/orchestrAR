# Refactoring Patterns for God-Files & Single Responsibility

## 1. Extract Service Object (Backend / Ruby / Python)
- **Problem**: Controller or model exceeds 250 lines with mixed business logic, email notifications, external API calls, and DB transactions.
- **Pattern**:
  - Keep controller skinny: validate params, call service, return response.
  - Create dedicated service in `app/services/[scope]/[action]_service.rb` or `services/[action].py`.
  - Service does ONE thing and returns an explicit result object (e.g. `Result.success(data)` or `Result.failure(error)`).

## 2. Extract Subcomponents & Custom Hooks (Frontend / React / Frontend Frameworks)
- **Problem**: TSX file exceeds 400 lines containing form state, modal logic, layout rendering, and network queries.
- **Pattern**:
  - Extract stateful business logic into `use[Feature]State.ts` or `use[Feature]Query.ts`.
  - Extract atomic UI elements (e.g. `HeroBadges.tsx`, `HeroCTA.tsx`, `ScheduleRow.tsx`) into subcomponents under `components/` or `features/[feature]/components/`.
  - Main component acts as clean composer under 150 lines.

## 3. Extract Value Objects & Strategy Objects
- **Problem**: A class accumulates 10+ helper methods with switch statements and complex conditionals.
- **Pattern**:
  - Extract calculation or formatting logic into an immutable Value Object or Strategy class.
  - Inject strategy via polymorphism rather than spreading switch-cases across 500 lines.
