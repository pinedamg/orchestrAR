---
name: dbml-schema
description: >-
  Standardizes database modeling using DBML (@dbml/cli) as a Single Source of Truth.
  Agents author compact schemas in .dbml and compile diagrams and SQL DDL deterministically (0 LLM tokens).
---

# DBML Schema Skill (Single Source of Truth)

## 1. Core Principle: Single Source of Truth

**PROHIBITED**: Having the AI hand-draw Mermaid diagrams AND write SQL/ORM migration code from scratch (this duplicates token consumption and causes schema drift between diagrams and actual code).

**2026 Protocol**:
1. The AI authors the schema in **DBML** (`schema.dbml`): ultra-compact syntax that consumes ~70% fewer tokens than SQL or Mermaid.
2. A deterministic `@dbml/cli` command (0 tokens) compiles the file into production-ready SQL DDL.
3. Visual diagrams are generated automatically or rendered in tools like dbdocs/dbdiagram without LLM tokens.

## 2. Environment Pre-Check (Agnostic & Offline-Safe)

Before invoking commands, verify CLI availability:

```bash
# 1. Verify global binary
which dbml2sql >/dev/null 2>&1

# 2. Or verify local npx availability without forcing hanging network downloads
npx --no-install @dbml/cli --version >/dev/null 2>&1
```

If not installed globally, use `npx @dbml/cli` or suggest development installation:
`npm install -g @dbml/cli`

## 3. Compact DBML Reference Syntax

Example for `docs/schema.dbml`:

```dbml
Table users {
  id integer [pk, increment]
  email varchar(255) [unique, not null]
  role varchar(50) [default: 'buyer']
  created_at timestamp [default: `now()`]
}

Table orders {
  id integer [pk, increment]
  user_id integer [not null, ref: > users.id]
  total decimal(10,2) [not null]
  status varchar(50) [default: 'pending']
  created_at timestamp [default: `now()`]
}

Table order_items {
  id integer [pk, increment]
  order_id integer [not null, ref: > orders.id]
  product_id integer [not null]
  quantity integer [default: 1]
  unit_price decimal(10,2) [not null]
}
```

## 4. Deterministic DDL Generation (0 Tokens)

Generate SQL migrations directly targeting the project's database engine:

```bash
# PostgreSQL
npx @dbml/cli dbml2sql schema.dbml --postgres -o db/migrations/migration.sql

# MySQL
npx @dbml/cli dbml2sql schema.dbml --mysql -o db/migrations/migration.sql

# SQLite
npx @dbml/cli dbml2sql schema.dbml --sqlite -o db/migrations/migration.sql
```

## 5. ORM Mapping

- **ActiveRecord (Rails)**: Translate fields from `schema.dbml` into `rails g migration ...` arguments or equivalent generators.
- **Prisma (Node/TS)**: Use `npx dbml-to-prisma` or synchronize models directly with DBML types.
- **Drizzle / SQLAlchemy**: Types and indexes defined in DBML serve as the strict validation reference.

## 6. Syntactic Validation (0 Tokens)

To verify that a `.dbml` file has no syntax errors without spending LLM tokens:

```bash
npx @dbml/cli dbml2sql schema.dbml >/dev/null
```
If the exit code is 0, the schema is syntactically valid.
