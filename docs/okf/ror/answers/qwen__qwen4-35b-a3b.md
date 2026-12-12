# ror knowledge benchmark — answers
# Model: openrouter/qwen/qwen4-35b-a3b   (provider-stripped id: qwen/qwen4-35b-a3b)
# CLOSED-BOOK via ocode run, tools denied, empty scratch cwd. corpus_rev 1.

```yaml
- id: ror-activerecord-01
  answer: |
    Yes. Since Rails 5, `belongs_to` is required by default (`config.active_record.belongs_to_required_by_default = true`, and effectively enforced by the framework). If the associated parent record is nil when you save, the save fails with a validation error ("Must exist") on that association. To make it optional, add `optional: true` to the `belongs_to` declaration: `belongs_to :user, optional: true`.

- id: ror-activerecord-02
  answer: |
    `has_and_belongs_to_many` (HABTM) uses a bare join table with no model: no extra attributes on the join, no validations or callbacks on the join record, and you can't easily query or order through the join. `has_many :through` introduces a real join model, so you can store join-level data (e.g., `role`, `created_at`, `approved`), validate it, add callbacks, and reuse it. Reach for `has_many :through` almost always; use HABTM only for a trivial, data-less many-to-many where you want the leanest setup and don't need join metadata.

- id: ror-activerecord-03
  answer: |
    `dependent: :destroy` instantiates each associated record and calls `destroy` on it, so model callbacks (`before_destroy`, `after_destroy`) and dependent associations fire. `dependent: :delete_all` issues a single SQL `DELETE` — no callbacks, no instantiation, fastest. `dependent: :nullify` sets the foreign key column(s) to `NULL` on the associated rows; it doesn't destroy them and doesn't run their callbacks. Choose based on whether you need the lifecycle hooks: `:destroy` for correctness with callbacks, `:delete_all` for bulk cleanup, `:nullify` for optional associations you want to keep but unlink.

- id: ror-activerecord-04
  answer: |
    The uniqueness *validation* and the *insert* are two separate, non-atomic steps. Under concurrency, two requests can both pass validation before either writes, so duplicate rows get created. The validation is also only as good as the query it runs. You must add a unique index (or unique constraint) on the column in the database: `add_index :users, :email, unique: true`. The index is what actually guarantees uniqueness; the validation just gives you a friendly error.

- id: ror-activerecord-05
  answer: |
    `normalizes` (Rails 7.1) declares that an attribute should be transformed on assignment: `normalizes :email, with: ->(e) { e.strip.downcase }`. The value is normalized before validation and before save. That's the key advantage over a `before_save` callback: with `before_save`, the uniqueness (or other) validation runs against the *un-normalized* value, so "Foo@Example.com " and "foo@example.com" look different to the validator. Normalizing on assignment means validations, callbacks, and the persisted value all see the same canonical form.

- id: ror-querying-01
  answer: |
    - `includes`: eager-loads the association, but Rails decides *how*. If you also use `where` referencing the association (or `references`), it does an `eager_load` (LEFT OUTER JOIN, one query). Otherwise it does a `preload` (separate query per association). So `includes` is the "smart" one whose query plan depends on the rest of the query.
    - `preload`: always loads the association with a separate SELECT, never a join. Two queries: one for the parents, one for the children.
    - `eager_load`: always uses a LEFT OUTER JOIN and returns everything in a single query.
    Use `preload` when you want predictable separate queries, `eager_load` when you need the join (e.g., filtering/sorting on the association in the same query), and `includes` as the general default.

- id: ror-querying-02
  answer: |
    This is the N+1 query problem: one query for the posts, then one additional query per post to load its `author`. Fix it by eager loading the association in the controller (or wherever the collection is built): `@posts = Post.includes(:author)` (or `preload`/`eager_load`). That reduces it to a constant number of queries regardless of how many posts there are. You can also use counter caches for aggregate counts, but eager loading is the direct fix.

- id: ror-querying-03
  answer: |
    - `find(id)`: returns a single record; raises `ActiveRecord::RecordNotFound` if no row matches (which Rails renders as a 404). `find([1,2])` returns a relation/collection.
    - `find_by(...)`: returns a single record or `nil` if nothing matches; no exception.
    - `where(...)`: always returns an `ActiveRecord::Relation` (a lazy query), never a single record. It's empty (not nil) when nothing matches, so you can chain and call `.any?`, `.first`, etc.
    Rule of thumb: `find` for "must exist, 404 otherwise", `find_by` for "may or may not exist, nil otherwise", `where` for "give me the set".

- id: ror-querying-04
  answer: |
    `User.pluck(:email)` runs a single `SELECT email FROM users` and returns a plain array of email strings — no model objects are instantiated. `User.all.map(&:email)` loads every full `User` record (all columns), builds an ActiveRecord object for each row, and only then extracts the email. That wastes memory and CPU on object construction and transfers far more data than needed. `pluck` is the right tool when you only want specific columns as raw values.

- id: ror-callbacks-transactions-01
  answer: |
    `after_save` runs *inside* the database transaction, before it commits. If a later callback or the transaction itself rolls back, you've already sent the email or hit the external API for a record that was never actually persisted — a side effect on data that doesn't exist. `after_commit` runs only after the transaction has successfully committed, so the side effect fires exactly when the data is durable. It also respects `after_commit on: :create/update/destroy` scoping. For anything that must only happen on real, committed state, `after_commit` is correct.

- id: ror-callbacks-transactions-02
  answer: |
    `save` returns `false` when validation fails and populates `record.errors`; it does not raise. `save!` raises `ActiveRecord::RecordInvalid` in that case. Similarly, `create` returns the saved record (or an unsaved one on failure), while `create!` raises `ActiveRecord::RecordInvalid` if it can't save. Use the bang versions when a failure is genuinely exceptional and you want an exception to bubble up; use the non-bang versions when you want to inspect `errors` and handle it.

- id: ror-callbacks-transactions-03
  answer: |
    Raise `ActiveRecord::Rollback` inside the block to force a rollback. What's special about it: it does *not* propagate to the caller — the transaction silently rolls back and the method returns normally (the block's return value is discarded), so you don't have to catch it. Any other exception you raise will roll back the transaction *and* propagate up. Also note that in a nested `transaction` block, `ActiveRecord::Rollback` only rolls back to that nested savepoint, not the whole outer transaction.

- id: ror-callbacks-transactions-04
  answer: |
    On `save` of a new record, the order is roughly: `before_validation` → validations → `after_validation` → `before_save` → `before_create` → INSERT → `after_create` → `after_save` → `after_commit`. (`before_create`/`after_create` fire only on create, not update.) Heavy callbacks are a design smell because they hide side effects: the same `save` can trigger network calls, cache writes, or cascading changes that are invisible at the call site, hard to test in isolation, and easy to get wrong with ordering and transaction interactions. Side effects that depend on committed state belong in `after_commit` or, better, in an explicit service/observer rather than buried in the model's callback chain.

- id: ror-migrations-schema-01
  answer: |
    Use a single `change` method when every operation in it is reversible — Rails knows how to run the inverse automatically (e.g., `add_column`, `remove_column` with a type/block, `add_index`, `create_join_table`, `rename_table`). You need separate `up`/`down` methods when an operation is irreversible or Rails can't infer the inverse: raw `execute` SQL, `change_column` with type changes that can't be safely reversed, `remove_column` without enough info, or anything data-dependent. In those cases, write explicit `up` and `down` (and wrap irreversible parts in `reversible` blocks if you want partial reversibility).

- id: ror-migrations-schema-02
  answer: |
    `schema.rb` is a Ruby-DSL dump of the database schema — portable, readable, and the default. `structure.sql` is a raw SQL dump of the actual schema, including database-specific objects. Switch to `structure.sql` when your database uses features `schema.rb` can't represent: PostgreSQL extensions, custom/enum types, triggers, functions, stored procedures, views, or other non-standard DDL. If you're on Postgres and rely on any of those, set `self.schema_format = :sql` in `config/application.rb`.

- id: ror-migrations-schema-03
  answer: |
    Two dangerous operations on large tables: (1) adding a column with a non-null default — on older PostgreSQL this rewrites/locks the whole table (PG 11+ made defaults fast, but the general risk of long locks remains); (2) adding or removing an index without `CONCURRENTLY`, or adding a foreign key / changing a column type, which can take an exclusive lock and block writes. Do them safely by: adding the column as nullable then backfilling in batches; creating/dropping indexes with `CREATE INDEX CONCURRENTLY` / `DROP INDEX CONCURRENTLY`; adding FKs with `NOT VALID` then `VALIDATE CONSTRAINT` in a separate step; setting `lock_timeout` / `statement_timeout` so a blocked migration fails fast instead of piling up; and using tools like `pg_repack`, `gh-ost`, or `pt-online-schema-change` for heavy rewrites. Always test against a production-sized copy.

- id: ror-migrations-schema-04
  answer: |
    `add_reference :comments, :post, foreign_key: true` adds a `post_id` bigint column to `comments` and a foreign key constraint referencing `posts.id`. (Note: `add_reference` does not add an index by default — you pass `index: true` for that.) You want the FK to enforce referential integrity at the database level (no orphaned comments pointing at deleted posts), and you want an index on `post_id` because joins and lookups by foreign key (`Post.find(id).comments`) would otherwise scan the whole `comments` table. PostgreSQL does not automatically index FK columns (MySQL/InnoDB does), so on Postgres the explicit index is essential.

- id: ror-controllers-routing-01
  answer: |
    `resources :photos` generates the seven standard RESTful routes for a resource, mapping to controller actions: `index` (GET /photos), `show` (GET /photos/:id), `new` (GET /photos/new), `edit` (GET /photos/:id/edit), `create` (POST /photos), `update`/`patch` (PATCH/PUT /photos/:id), and `destroy` (DELETE /photos/:id). It also defines the named helpers `photos_path` and `photo_path(id)`.

- id: ror-controllers-routing-02
  answer: |
    Strong Parameters prevent mass-assignment attacks: without them, a malicious client could inject extra params (e.g., `admin: true`, `role: "owner"`) and have them assigned straight to the model. `params.require(:user)` asserts that the `:user` key exists in the params (raising `ActionController::ParameterMissing` if not) and returns an `ActionController::Parameters` object; `.permit(:name, :email)` whitelists exactly those keys as allowed for mass assignment. Only permitted keys can be passed to `User.new(...)`/`update(...)`; unpermitted keys are filtered out (and logged, or raise depending on `config.action_controller.action_on_unpermitted_parameters`).

- id: ror-controllers-routing-03
  answer: |
    `before_action` (alias `before_filter`) registers a callback that runs before the controller action, typically for authentication, authorization, or setting up shared state. If the filter renders or redirects (or calls `head`), the action is *not* executed — Rails treats the response as complete and halts the filter chain and the action. You can also explicitly stop the chain with `throw :abort`. This is why a `before_action` that authenticates and redirects unauthenticated users works: the real action never runs.

- id: ror-controllers-routing-04
  answer: |
    A `member` route is scoped to a single record — it includes the `:id` segment and operates on one instance (e.g., `get :favorite, on: :member` → `GET /photos/:id/favorite`). A `collection` route is scoped to the whole collection — no `:id`, operates on the set (e.g., `get :search, on: :collection` → `GET /photos/search`). A successful API `create` should return HTTP `201 Created`, ideally with a `Location` header pointing at the new resource.

- id: ror-controllers-routing-05
  answer: |
    Rails 8's `bin/rails generate authentication` scaffolds a sessions-based authentication system using built-in Rails machinery: password-based sign up/sign in, password resets, email confirmation, `current_user`, rate limiting, and a lightweight, readable set of controllers/models (bcrypt-hashed passwords, no external gem). It differs from Devise in that it's first-party, has far less magic and fewer moving parts, is easier to read and customize, and avoids a heavy dependency — but it's intentionally minimal: no OAuth/social login, no ORM-agnostic extras, no built-in admin, fewer modules. Pick the generator for standard app auth; pick Devise when you need its broader feature set or ecosystem.

- id: ror-views-helpers-01
  answer: |
    Render a partial with locals by passing a `locals:` hash: `render partial: "post", locals: { post: @post }` (shorthand: `render "post", post: @post`). The partial `_post.html.erb` then receives a local variable named `post`. For a collection, `render @posts` (or `render partial: "post", collection: @posts`) renders the `_post.html.erb` partial once per element, passing each element as a local named after the model (`post`), and uses each object's `to_param` for any URL helpers. It's the idiomatic way to render a list of homogeneous records.

- id: ror-views-helpers-02
  answer: |
    `form_with` unifies the old `form_for` (model-backed, block-based) and `form_tag` (URL-based, HTML-style) into one helper that works with both a model object and a plain URL/hash. In current Rails (7/8) the default is a **local** form — a standard HTML form submission, not remote/AJAX. (The `remote: true` default was deprecated and removed; if you want AJAX you opt in explicitly, e.g., via `data: { turbo: true }` or `remote: true`.)

- id: ror-views-helpers-03
  answer: |
    Rails uses a per-session CSRF (authenticity) token. `ApplicationController` includes `ActionController::RequestForgeryProtection`, which runs `verify_authenticity_token` as a `before_action` on all non-GET requests, comparing the submitted token against the session's. `form_with` automatically embeds a hidden `authenticity_token` field in the form (and sets the token in a meta tag for XHR/JS requests), so ordinary forms are protected without any extra work. You must not disable it casually; for APIs you typically use token-based auth instead.

- id: ror-views-helpers-04
  answer: |
    The fix belongs in the controller (or model), not the view — eager-load the association where the collection is fetched: `@posts = Post.includes(:author)`. You shouldn't "fix" it in the view because views are for presentation, not data loading; doing lazy loading inside the view hides the N+1, makes it invisible and untestable, and the problem will silently reappear wherever else `@posts` is used. Loading belongs at the data boundary so the query plan is explicit and consistent.

- id: ror-concerns-services-01
  answer: |
    `ActiveSupport::Concern` is a module mixin that adds structure to module composition. Its `included do ... end` block is evaluated in the context of the *including class* (with `self` being the class), so you can call class-level methods like `belongs_to`, `scope`, `validates`, or `include` other modules directly inside it. A plain module can't do this cleanly — you'd have to define `def self.included(base)` and manually `base.class_eval` or repeat boilerplate. Concern also gives you `ClassMethods` (a nested module whose methods become class methods on the includer) and handles dependency ordering/prepending correctly, which plain modules don't.

- id: ror-concerns-services-02
  answer: |
    A service object is a plain Ruby object (PORO) that encapsulates a single business operation behind one public entry point (usually `#call` or `#perform`), keeping that logic out of models and controllers. Extract one when the operation spans multiple models, calls external services/APIs, orchestrates a multi-step workflow, or is too complex/branchy to live cleanly as a model method. If the logic is a simple attribute behavior or a single-table concern, it belongs in the model; if it's just routing/param handling, it stays in the controller. The trigger for extraction is "this doesn't fit naturally in either place and needs its own testable home."

- id: ror-concerns-services-03
  answer: |
    "Skinny controller, fat model" says controllers should stay thin — just parse params, call into the model/service, and pick a response — while the model carries the business logic and invariants. Taken too far, the model becomes a god object: every behavior, every external call, every bit of orchestration piles into one class, making it huge, slow to load, hard to test, and hard to reuse. The failure mode is trading an unreadable controller for an unreadable model. The real guideline is "thin controllers, well-organized domain logic" — which often means extracting service objects rather than inflating the model.

- id: ror-concerns-services-04
  answer: |
    A concern is a module that gets *mixed into* a class (`include MyConcern`) and extends that class with shared behavior — it inherits the includer's state and is reused across models/controllers via inclusion. A service object is an *instantiated object* (`MyService.new(...).call`) that encapsulates one operation and is composed/injected rather than inherited. Key difference: a concern adds behavior to an existing class and shares its identity; a service wraps a use case in its own object with its own dependencies and a single public interface, making it independently testable and composable without inheritance.

- id: ror-caching-jobs-01
  answer: |
    Russian-doll caching nests cache blocks inside each other in a view (e.g., caching a list of posts, and inside each post caching its comments). The inner fragment's cache key is built from the parent record's cache key, so the nesting mirrors the data structure. Using the record itself in the key (via `cache_key`/`cache_key_with_version`, which incorporates the record's `updated_at`/`updated_at` timestamp) makes invalidation automatic: when the record changes, its `updated_at` changes, so the cache key changes, and the stale fragment is simply missed and regenerated — you never have to manually expire it.

- id: ror-caching-jobs-02
  answer: |
    ActiveJob provides a common, adapter-agnostic interface for enqueueing and running background jobs — you write one job class and it works across Sidekiq, Resque, Delayed Job, GoodJob, Que, etc. The queue adapter is the pluggable backend that actually stores and dispatches jobs to workers. The default adapter (`:async` in development/production defaults, or `:test` in test) runs jobs in-process on a thread pool; it is **not** durable — jobs are lost if the process restarts and there's no persistence, retry, or monitoring. For production you must configure a real, persistent adapter (e.g., Sidekiq, GoodJob, Que) with a proper backend like Redis or Postgres.

- id: ror-caching-jobs-03
  answer: |
    Background job systems deliver jobs at-least-once: a job can run more than once due to retries after transient failures, redelivery after a worker crash, or duplicate enqueues. If the job isn't idempotent, running it twice produces duplicate side effects (double-charged cards, duplicate emails, doubled counters). Make a job idempotent by: making the operation naturally idempotent (set a state to a value rather than increment; use `find_or_create_by`), guarding with a unique database constraint or idempotency/dedupe key, checking "have I already done this?" before acting (e.g., `return if record.processed?`), and using sidekiq-idempotent-style extensions or a processed-jobs table. The goal is that N executions produce the same result as one.

- id: ror-caching-jobs-04
  answer: |
    `MyJob.perform_later` enqueues the job onto the queue adapter so it runs later in a background worker; `MyJob.perform_now` runs the job's logic synchronously, immediately, in the current process/thread (no queueing). Pass a record's **id** rather than the record object because: (1) the record may change or be deleted between enqueue and execution, so a stale in-memory object would act on outdated data — re-fetching by id gets the current state; (2) serializing a whole ActiveRecord object is heavier and can trigger lazy loading / GlobalID issues inside the job; (3) looking up by id inside the job is explicit and avoids surprises if the record no longer exists (handle `nil`). IDs are stable references; objects are snapshots.
```
