---
name: ror-tuning-qwen-qwen4-35b-a3b
description: Corrective Rails guidance for qwen/qwen4-35b-a3b on migrations and schema dumps.
when_to_use: Active model canonical id is qwen/qwen4-35b-a3b AND the repo is a Ruby on Rails app (config/application.rb or bin/rails present).
tuned_for: qwen/qwen4-35b-a3b
tuned_version: "4"
stack: ror
source_scorecard: docs/okf/ror/scores/qwen__qwen4-35b-a3b.md
threshold: 0.85
revalidate_when: model_version changes
---

# Rails corrections for qwen/qwen4-35b-a3b

## migrations-schema

- `add_reference :comments, :post, foreign_key: true` creates the `post_id` column, an index on it (`index: true` is the default since Rails 5; do not add a second one), and a DB-level foreign-key constraint. The index is on by default; the foreign key is the opt-in part (`foreign_key: true`).
- Never say `add_reference` / `t.references` skips the index. Pass `index: false` only to opt out.
- `schema.rb` and `structure.sql` are both the canonical snapshot of the current schema. `db:schema:load` (and `db:setup`, `db:test:prepare`) builds a fresh or test database from that snapshot; it does not replay migration history. Say this explicitly when asked how the two files are used.
- Switch to `structure.sql` (`config.active_record.schema_format = :sql`) only when the database has features the Ruby DSL cannot express: triggers, functions, custom types, check/exclusion constraints, views.
- When asked about reversibility, state both halves: `change` is for auto-reversible operations where Rails infers the `down`; use `up`/`down` or `reversible` for irreversible operations (raw `execute` SQL, data changes, `remove_column` without type info).
