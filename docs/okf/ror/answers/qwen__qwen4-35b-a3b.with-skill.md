# ror — with-skill answers
# Model: openrouter/qwen/qwen4-35b-a3b, derived skill prepended, closed-book, tools denied.

```yaml
- id: ror-activerecord-01
  answer: |
    Yes. Since Rails 5, `belongs_to` is required by default (`config.active_record.belongs_to_required_by_default = true`, on in all modern apps). If the associated parent is missing, the object fails validation with the error "must exist" and `save` returns false (or `save!` raises `ActiveRecord::RecordInvalid`). Make it optional with `belongs_to :user, optional: true`. (You can also opt out globally with the config flag, but per-association `optional: true` is the idiomatic choice.)

- id: ror-activerecord-02
  answer: |
    `has_and_belongs_to_many` (HABTM) uses a bare join table with no model behind it — just two foreign keys and nothing else. `has_many :through` goes through an explicit join model (e.g. `Membership` with `user` and `group` belongs_to's), which gives you a real ActiveRecord class you can add columns, validations, callbacks, timestamps, and scopes to.

    Reach for `has_many :through` almost always. Since Rails 4 it supports everything HABTM can do plus `accepts_nested_attributes_for`, join-model data, and easier querying. HABTM is only a convenience for simple many-to-many links where you never need data on the join itself, and even then it's usually not worth it.

- id: ror-activerecord-03
  answer: |
    - `dependent: :destroy` — loads each child record and calls `destroy` on it, so child `before_destroy`/`after_destroy` callbacks and validations run. Slowest, but correct when children have their own teardown logic or dependent associations.
    - `dependent: :delete_all` — issues a single `DELETE FROM ... WHERE ...` without instantiating the children. No child callbacks run (only DB-level `ON DELETE` constraints). Fast, but skips cleanup logic.
    - `dependent: :nullify` — runs a single `UPDATE ... SET child_id = NULL`, leaving the children in place but clearing the association. Useful when the parent goes away but the children should survive as orphans.

    Use `:destroy` when the child has meaningful lifecycle logic, `:delete_all` for pure cleanup, `:nullify` when the child should outlive the parent.

- id: ror-activerecord-04
  answer: |
    `validates :email, uniqueness: true` is a check-then-act pattern: it runs a `SELECT` to see whether the value exists, then saves. Two concurrent requests can both pass the check before either commits, so you get duplicate rows. The validation also only protects the app layer — direct SQL, imports, or other writers bypass it.

    What you must add is a database-level unique index: `add_index :users, :email, unique: true` (plus `scope:`/`where:` options to match any scoped validation). Then rescue `ActiveRecord::RecordNotUnique` (or `PG::UniqueViolation`) and retry or surface a friendly error. The index is the real guarantee; the validation is just nicer error messages.

- id: ror-activerecord-05
  answer: |
    `normalizes :email, with: ->(email) { email.to_s.downcase.strip }` declares that an attribute's value should be transformed before it is validated and persisted. Rails applies the normalization to the attribute whenever the record is saved (and it participates in validation), so the cleaned value is what gets checked and stored.

    It's better than a `before_save` callback because normalization has to happen *before* validation (otherwise a uniqueness check runs against the un-normalized value and lets duplicates through), and `normalizes` hooks in at the right point in the lifecycle. It's also declarative, composable (multiple normalizers stack), and inherited cleanly through the model hierarchy, whereas callback ordering and `before_save` semantics are easier to get wrong and don't guarantee the pre-validation timing you need.

- id: ror-querying-01
  answer: |
    All three eager-load an association, but differently:

    - `preload` — always runs a separate query for the association (`SELECT * FROM authors WHERE id IN (...)`) and stitches the results in memory. Two queries total, no join.
    - `eager_load` — always uses a single `LEFT OUTER JOIN` query and builds the whole object graph from that one result set.
    - `includes` — smart default: it uses `preload` unless the query also references the association in a `where`/`joins`/`order` (via `references`), in which case it switches to `eager_load`. So `includes` alone = separate queries; `includes(:author).where(authors: {name: "X"})` = one joined query.

    `preload` is usually the better default (predictable, works with pagination); `eager_load` is right when you need to filter or sort on the joined table in SQL.

- id: ror-querying-02
  answer: |
    That's the N+1 query problem: one query for the posts, then one extra query per post to load its author.

    Fix it by eager loading: `@posts = Post.includes(:author)` (or `preload(:author)` if you don't need filtering on the association). Now Rails loads all authors in one additional query instead of one per post. If you need to filter/sort by the author in SQL, `includes` will automatically switch to a join (`eager_load`), or you can be explicit with `Post.joins(:author).where(...)` plus `preload`/`eager_load`. For deeper graphs, chain it: `includes(comments: :author)`.

- id: ror-querying-03
  answer: |
    - `find(id)` — returns a single record (or an array if you pass several ids). Raises `ActiveRecord::RecordNotFound` when nothing matches.
    - `find_by(...)` — returns a single record or `nil` when nothing matches. (`find_by!` raises instead of returning nil.)
    - `where(...)` — returns an `ActiveRecord::Relation`, i.e. a lazy, chainable query object, not a record. Nothing hits the database until you enumerate it or call a terminal method like `.first`, `.count`, `.to_a`. Empty result = empty relation, which is falsy-ish but not nil.

    Rule of thumb: `find` when a missing record is a bug, `find_by` when "not found" is a normal outcome, `where` when you want a composable query.

- id: ror-querying-04
  answer: |
    `User.pluck(:email)` generates `SELECT email FROM users` and returns a plain Array of strings. `User.all.map(&:email)` loads every full `User` object — all columns, type casting, callbacks-free but object-instantiation-heavy — into memory, then throws almost all of it away.

    `pluck` is better because it selects only the column you need, skips ActiveRecord object instantiation (no hydration, no memory bloat, no GC pressure), and returns exactly the data you asked for. It also works on relations and supports `pluck(:id, :name)` for multiple columns. The tradeoff: `pluck` returns raw values without type casting or model methods, so use it for read-only projections, not when you need record behavior.

- id: ror-callbacks-transactions-01
  answer: |
    `after_save` runs inside the transaction, before it commits. If a later step rolls the transaction back, your email is already sent or your API already called — an irreversible side effect for a record that no longer exists. It also fires for every save, including updates you may not care about.

    `after_commit` runs only after the database transaction has successfully committed, so the row is guaranteed to be durable and visible to other connections/workers. That's exactly the semantics you want for "tell the outside world this happened": enqueue the mailer or hit the API only once the data is real. Use `after_commit :send_notification, on: :create` to restrict it to creates. If the job itself must be transactional with the record, that's a different problem (use a transactional outbox), but for fire-and-forget side effects `after_commit` is the correct hook.

- id: ror-callbacks-transactions-02
  answer: |
    `save` returns `true` or `false`; on validation failure it returns false and populates `record.errors`. `save!` raises `ActiveRecord::RecordInvalid` instead, so you get an exception rather than a boolean you might forget to check.

    `create` is `new` + `save` (returns the object, false if invalid); `create!` is `new` + `save!` (raises on invalid). Same distinction applies to `update`/`update!` and `save!` vs `save` in general.

    Use the bang versions when an invalid record is a genuine error you want to crash on (or rescue explicitly); use the non-bang versions when you need to inspect `errors` and re-render a form.

- id: ror-callbacks-transactions-03
  answer: |
    Raise `ActiveRecord::Rollback` inside the block:

    ```ruby
    ActiveRecord::Base.transaction do
      # ...
      raise ActiveRecord::Rollback
    end
    ```

    What's special: `ActiveRecord::Rollback` is swallowed by the transaction machinery — it rolls the transaction back but does *not* propagate out of the `transaction` call, so the surrounding code continues normally and no exception escapes to a generic rescue. Any other exception you raise will roll back the transaction *and* bubble up. So `ActiveRecord::Rollback` is the "quiet rollback" — use it when rollback is an expected control-flow outcome, and a real exception when it's an error you want callers to see.

- id: ror-callbacks-transactions-04
  answer: |
    For a new record, `save` fires roughly in this order:

    1. `before_validation`
    2. validations run
    3. `after_validation`
    4. `before_save`
    5. `before_create`
    6. the INSERT happens
    7. `after_create`
    8. `after_save`
    9. `after_commit` (if inside a transaction)

    (`before_destroy`/`after_destroy` etc. belong to the destroy path; on update you get `before_update`/`after_update` in the same slot as create.)

    Heavy callbacks are a design smell because they hide side effects inside an implicit lifecycle: the same `save` can trigger emails, API calls, cache busting, and cascading writes that are invisible at the call site, hard to test, hard to reorder, and easy to fire twice or at the wrong time. They also make records expensive and surprising to save from anywhere (console, job, import). Prefer explicit service objects or `after_commit` hooks with narrow scope over fat callback chains.

- id: ror-migrations-schema-01
  answer: |
    Use a single `change` method when every operation in the migration has a reversible counterpart Rails knows how to invert — e.g. `add_column`/`remove_column` (with type info), `add_index`/`remove_index`, `create_table`/`drop_table`, `rename_column`, `change_column_default`, `add_timestamps`/`remove_timestamps`. Rails infers the `down` from the `change`.

    Write explicit `up`/`down` (or wrap pieces in `reversible do ... end`) when the operation is irreversible or Rails can't guess: raw `execute` SQL, data migrations/backfills, `remove_column` without type information, `change_column` where the inverse is ambiguous, or anything where the "undo" is a different operation than the inverse of the forward step. If you truly can't reverse it, raise `ActiveRecord::IrreversibleMigration` in `down` so `rails db:rollback` fails loudly instead of silently doing the wrong thing.

- id: ror-migrations-schema-02
  answer: |
    Both are canonical snapshots of the current schema, not migration history.

    - `schema.rb` is a Ruby DSL description of the schema, generated by `db:migrate`/`db:schema:dump`. It's database-agnostic and readable, and `db:schema:load` (also used by `db:setup` and `db:test:prepare`) rebuilds a fresh or test database from it without replaying migrations.
    - `structure.sql` is the raw SQL dump of the actual schema (`config.active_record.schema_format = :sql`). It captures everything the Ruby DSL can't express: stored procedures, functions, triggers, custom types/enums, check and exclusion constraints, views, sequences, and other DB-specific features.

    Switch to `structure.sql` only when your database uses features the Ruby DSL can't represent — typically Postgres extensions, custom types, or constraint/view logic. The cost is that it's less portable across adapters and harder to diff/review, so don't adopt it just for habit.

- id: ror-migrations-schema-03
  answer: |
    Two classic offenders:

    1. **Adding an index on a large table.** A plain `add_index` takes a lock that blocks writes for the duration. Do it with `add_index :posts, :user_id, algorithm: :concurrently` inside a migration with `disable_ddl_transaction!` (Concurrent Index builds can't run inside a transaction block), or use an online-schema-change tool.
    2. **Adding a column with a default, or changing a column type, on a big table.** On older PostgreSQL this rewrites the whole table and locks it. Safe pattern: add the column as nullable with no default, backfill in batches (chunked `UPDATE ... WHERE id BETWEEN ...` or a background job), then set the default/constraint separately. For type changes, add a new column, dual-write, backfill, swap, then drop the old one.

    Others worth naming: `remove_column` (two-step deploy — stop reading/writing it first, drop later), `execute` with raw DDL, and any migration that runs a long query inside the migration transaction. General rule: keep migrations short, avoid holding locks, and split risky changes into deploy + backfill + cleanup.

- id: ror-migrations-schema-04
  answer: |
    It generates three things on the `comments` table:

    1. a `post_id` bigint column,
    2. an index on `post_id` — this is the default since Rails 5, so do **not** add a second `add_index :comments, :post_id` (that would be a duplicate), and
    3. a database-level foreign-key constraint referencing `posts.id` (that's the `foreign_key: true` part — the opt-in piece).

    Why both: the index makes lookups, joins, and `dependent: :destroy`/`delete_all` on the child side fast (and Postgres/MySQL require an index on the referencing column for efficient FK enforcement anyway), while the foreign key guarantees referential integrity at the DB level — no orphaned comments, and the constraint holds even for writes that bypass Rails. They solve different problems: performance vs. correctness. Pass `index: false` only if you deliberately want to skip the index.

- id: ror-controllers-routing-01
  answer: |
    `resources :photos` generates the seven standard RESTful routes for a plural resource:

    | Verb | Path | Helper | Action |
    |---|---|---|---|
    | GET | /photos | photos_path | index |
    | GET | /photos/new | new_photo_path | new |
    | GET | /photos/:id | photo_path | show |
    | GET | /photos/:id/edit | edit_photo_path | edit |
    | POST | /photos | photos_path | create |
    | PATCH/PUT | /photos/:id | photo_path | update |
    | DELETE | /photos/:id | photo_path | destroy |

    They map to `PhotosController#index, #new, #show, #edit, #create, #update, #destroy`. You can trim with `only:`/`except:`, and `resources` (vs `resource` for singular) is the plural form. `member`/`collection` blocks add extra routes on top.

- id: ror-controllers-routing-02
  answer: |
    Strong Parameters prevent mass-assignment vulnerabilities: without them, `User.new(params[:user])` lets a malicious client inject attributes like `admin: true` or `password_digest` that were never meant to be settable.

    `params.require(:user)` asserts that the request actually contains a `:user` key and returns that sub-hash — raising `ActionController::ParameterMissing` if it's absent (which also gives you a 400 instead of a silent nil). `.permit(:name, :email)` then whitelists which keys may be assigned; everything else is filtered out (and Rails logs unpermitted parameters). Nested attributes use `permit(address: [:street, :zip])`, arrays use `permit(:tags => [])`, and `permit!` bypasses the check (avoid it). The permitted object is what you pass to `new`/`update`.

- id: ror-controllers-routing-03
  answer: |
    `before_action` (Rails 6+; previously `before_filter`) registers a callback that runs before the controller action, typically for authentication, authorization, setting up instance variables, or redirects. You scope it with `only:`, `except:`, `if:`/`unless:`.

    If the callback renders or redirects, the action is **not** executed — Rails considers the response already sent and halts the filter chain, so the rest of the callback chain and the action body are skipped. That's how `before_action :authenticate` works: unauthenticated users get redirected from the callback and never reach the action. If you just want to stop the chain without producing a response, use `throw :abort` (Rails 6+) instead of rendering.

- id: ror-controllers-routing-04
  answer: |
    A `member` route operates on a single existing record, so the route includes the `:id` segment:

    ```ruby
    resources :articles do
      member { get :preview }   # GET /articles/:id/preview
    end
    ```

    A `collection` route operates on the collection as a whole, with no id:

    ```ruby
    resources :articles do
      collection { get :search } # GET /articles/search
    end
    ```

    For a successful API `create`, the correct status is **201 Created** (ideally with a `Location` header pointing at the new resource). 200 is acceptable if you're returning the created body, but 201 is the RESTful answer; 422 Unprocessable Entity is the conventional response for validation failures, and 204 for a successful delete.

- id: ror-controllers-routing-05
  answer: |
    Rails 8 ships `bin/rails generate authentication`, a built-in generator that scaffolds session-based email/password auth with no external gems. It gives you a `User` model with `has_secure_password` (email + password_digest), the `Current` attributes pattern for request-scoped `current_user`, login/logout controller actions and routes, password reset flows, and the supporting views/migrations wired into a default Rails 8 app (alongside Solid Cache/Queue/Cable, Thruster, Kamal 2).

    The difference from Devise: it's generated code you own and can read/edit, with a much smaller surface — no Warden dependency, no DSL magic, no module system. That makes it easier to customize and reason about, and it fits Rails 8's "batteries included but boring" philosophy. Devise is still the right call when you need its breadth out of the box: OAuth/OmniAuth providers, confirmable/recoverable/lockable modules, token auth for APIs, mature i18n mailers, and a huge ecosystem. Rule of thumb: built-in generator for a standard app you control; Devise when you need advanced auth features or heavy customization without writing it yourself.

- id: ror-views-helpers-01
  answer: |
    Render a partial with locals like this:

    ```erb
    <%= render "post", post: @post %>
    <%= render partial: "posts/post", locals: { post: @post, show_author: true } %>
    ```

    The partial lives at `app/views/posts/_post.html.erb` and references `post` as a local variable.

    `render @posts` (passing a collection of AR objects) is implicit collection rendering: Rails renders `_post.html.erb` once per item, passing each object as the `post` local automatically (named after the model's singular). You can control it explicitly with `render partial: "post", collection: @posts, as: :post`, and add `cached: true` for fragment caching, `spacer_template:` between items, or `locals:` for extra data shared by every item.

- id: ror-views-helpers-02
  answer: |
    `form_with` unifies the old `form_for` (model-bound, AR-object aware) and `form_tag` (plain, non-model) helpers into one API: you pass `model:` for object-backed forms or `url:`/`scope:` for ad-hoc forms, and it figures out the method, action, and field names.

    In current Rails (6.1 onward, and definitely 7/8) `form_with` defaults to `local: true` — a standard, non-remote HTML form that does a normal browser submission and page reload. It is **not** AJAX by default. To get remote/AJAX submission you opt in with `local: false` (or `form_with ..., remote: true` on older versions), which uses UJS/Turbo-driven behavior. The Rails 6.0 default of `local: false` was controversial and was reverted in 6.1, so don't assume AJAX is the default.

- id: ror-views-helpers-03
  answer: |
    Rails uses the CSRF (synthesizer) token pattern: `ApplicationController` includes `protect_from_forgery` (defaulting to `with: :exception` in modern Rails), which stores a per-session secret and, for each form, a one-time masked token derived from it. On any non-GET request Rails verifies the submitted token against the session; a mismatch raises `ActionController::InvalidAuthenticityToken` (422). The per-form masking prevents token-reuse attacks like BEAST.

    `form_with` does the work for you automatically: it embeds a hidden `authenticity_token` field in every form it generates, so you don't add it by hand. For JavaScript-driven requests you also need the token available — Rails provides `csrf_meta_tags` in the layout and `form_with`/`url_for` helpers that include it, and jQuery/UJS/Turbo pick it up for XHR. For API-only controllers where sessions don't apply, you skip CSRF (`skip_before_action :verify_authenticity_token`) and rely on token auth instead.

- id: ror-views-helpers-04
  answer: |
    The fix belongs in the controller (or wherever the query is built), not the view: eager-load the association there, e.g. `@posts = Post.includes(:author)` or `preload(:author)`, so all authors are fetched in one extra query before the view ever runs.

    Don't "fix" it in the view because: (1) views should be presentation-only — embedding query strategy there mixes concerns and makes the template harder to test and reuse; (2) a view-level workaround (memoization, lazy loading tricks) doesn't actually remove the N+1, it just hides or mitigates it, and the queries still happen; (3) the same N+1 will reappear anywhere else those posts are rendered, so fixing it at the source fixes it everywhere; and (4) you can't batch or join efficiently from inside a template loop. Eager loading in the controller fixes the root cause once, for every view and every caller.

- id: ror-concerns-services-01
  answer: |
    `ActiveSupport::Concern` is a module extension (you `extend ActiveSupport::Concern` in your module) that gives modules richer inclusion semantics than plain `include`.

    The key feature is the `included do ... end` block: code inside it is executed in the context of the *including class*, so you can call class-level methods on it — `include ActiveModel::Callbacks`, `extend ActiveModel::Naming`, declare `validates`, set up callbacks, or define class methods — without writing `base.class_eval` yourself. Plain modules can only hook `self.included(base)` and manually `class_eval`, which is clumsier and doesn't compose well.

    `ActiveSupport::Concern` also handles the `ClassMethods` convention automatically (a nested `module ClassMethods` gets `extend`ed into the includer), supports `included` blocks running in the right order across multiple concerns, and lets you use `delegate` and other macros at include time. The practical upshot: reusable behavior that can configure the host class cleanly, which is exactly what you need for concerns like `Presentable` or `Searchable`.

- id: ror-concerns-services-02
  answer: |
    A service object is a plain old Ruby object (PORO) that encapsulates a single business operation or workflow — typically a class with a `call` (or `perform`) method that takes inputs, does the work, and returns a result object. Example: `ChargeCustomer.call(order:, payment_method:)`.

    Extract one when the logic: spans multiple models or concerns (so it doesn't belong to any single model), involves external side effects (API calls, emails, payments), needs orchestration/transaction boundaries that don't fit a model callback, or is reused from controllers, jobs, and console alike. Also when a controller method or model method is growing branches and collaborators and becoming hard to test.

    Don't extract when the logic is a genuine invariant of one model (keep it there), or when it's a one-liner that adds indirection without payoff. The goal is a well-named unit of business behavior with a clear interface, not ceremony for its own sake. Related patterns: form objects (wrap params + validation), query objects (complex reads), and command/interactor objects.

- id: ror-concerns-services-03
  answer: |
    "Skinny controller, fat model" says controllers should do only HTTP-layer work — parse params, authenticate, call into the domain, pick a status code and template — while models own the business logic, validations, associations, and state transitions. The benefit: logic lives in one testable, reusable place instead of being duplicated across controllers, and controllers stay trivially readable.

    Taken too far, it produces **god models**: a single model accumulates every behavior that touches its data — billing, notifications, state machines, integrations — until it's a thousands-line class with dozens of responsibilities, circular dependencies, and slow, brittle tests. You also lose the ability to reason about what a "save" triggers, and logic that really belongs to an orchestration layer (multi-model workflows, external calls) gets forced into callbacks where it's hidden and hard to test.

    The balanced view: keep controllers thin, but don't pile everything into the model. Extract service objects/interactors for cross-model workflows and external side effects, keep the model focused on its own invariants and persistence, and let concerns share behavior without bloating any one class.

- id: ror-concerns-services-04
  answer: |
    The key difference is **mixing behavior into a class** vs. **encapsulating a unit of work as an object**.

    A concern is a module that gets `include`d/`extend`ed into a host class (usually a model or controller). It adds methods, validations, and callbacks *to that class* — the host gains the behavior and the concern has no independent existence or interface. It's for sharing cross-cutting behavior (e.g. `SoftDeletable`, `Searchable`) across classes that would otherwise duplicate it.

    A service object is a standalone class you instantiate and call: `MyService.new(args).call`. It owns its own state, dependencies, and a defined input/output contract, and it's invoked from a controller, job, or another service. It's for encapsulating a workflow or operation, and it's independently testable and composable.

    So: use a concern when the logic is behavior that belongs *on* a class; use a service when the logic is a *procedure* you invoke. A service can use concerns internally, but they're not interchangeable — a concern can't be "called," and a service shouldn't be mixed in.

- id: ror-caching-jobs-01
  answer: |
    Russian-doll caching is nesting cached fragments inside each other — e.g. a cached list of posts, where each post renders a cached partial, which itself contains cached comment fragments. The outer cache stores the whole rendered subtree; the inner caches store pieces of it.

    Invalidation becomes automatic because Rails builds cache keys from the record's `cache_key`, which incorporates the record's `updated_at` (and `cache_version` if you use it). When a post is updated, its `cache_key` changes, so the key for every fragment that referenced it changes too — the old entries are simply never looked up again and expire naturally. You don't have to manually expire child fragments when a parent changes; the key derivation does it for you. (Use `touch: true` on associations or `touch` the parent explicitly when a child changes but the parent's timestamp wouldn't otherwise move, so the parent's key also invalidates.)

- id: ror-caching-jobs-02
  answer: |
    ActiveJob is a common interface/abstraction over background job processors. You write job classes inheriting from `ApplicationJob`, define a `perform` method, and call `MyJob.perform_later(args)`. ActiveJob handles serialization of arguments (using GlobalID for ActiveRecord objects), queueing, retries, i18n, logging, and a consistent API — so you can swap the underlying processor without changing your job code.

    The queue adapter is the pluggable backend that actually persists and runs jobs: Sidekiq, Resque, Delayed::Job, GoodJob, Solid Queue, Redis, the in-memory `:async` adapter, `:inline`, or the `:test` adapter. `config.active_job.queue_adapter` selects it.

    The default adapter (`:async`, an in-memory thread pool) is **not** suitable for production: jobs live only in that process's memory, so they're lost on restart or deploy, they don't survive crashes, there's no persistence or retry across processes, and it doesn't scale beyond one process. Rails 8 apps typically use Solid Queue (or Sidekiq/GoodJob) for real production work. Use `:async`/`:inline` only for development and testing.

- id: ror-caching-jobs-03
  answer: |
    Background job systems generally guarantee *at-least-once* delivery: a job can run more than once because of retries after transient failures, network blips between the worker and the broker, a worker crashing after performing the side effect but before acking, or duplicate enqueues. If the job isn't idempotent, a second run causes real damage — duplicate emails, double charges, duplicated rows.

    Make jobs idempotent by making the effect itself converge to the same state no matter how many times it runs:

    - Use natural idempotency: `find_or_create_by`, `upsert`, or conditional updates instead of blind inserts.
    - Add an idempotency/deduplication key (a unique token stored with a unique DB index or a Redis `SETNX` with TTL) and skip the work if the key already exists.
    - Make state transitions one-way (e.g. only mark `paid` if not already paid) so re-running is a no-op.
    - Check external state before acting (query the provider, or store a reference to the created resource).
    - Wrap side effects in a transaction with the record change where possible, and use `unique_until`/locking helpers to prevent concurrent duplicates.

    Also design for safe retries: bounded retries with backoff, and a dead-letter queue so poison jobs don't loop forever.

- id: ror-caching-jobs-04
  answer: |
    `MyJob.perform_later(args)` enqueues the job: it serializes the arguments and pushes it onto the queue adapter to run later, in a worker process, returning immediately. `MyJob.perform_now(args)` runs the job synchronously, right there in the current process/thread — used in tests, the console, or when you genuinely need the work done before continuing (and it blocks).

    Pass the record's **id**, not the record itself, because:

    - Serialization: ActiveJob serializes arguments; passing an AR object relies on GlobalID, which adds overhead and can fail if the record is no longer findable.
    - Staleness: a serialized record snapshot can be out of date by the time the job runs; the job should re-fetch the current record from the DB.
    - Robustness: if the record is destroyed before the job executes, GlobalID deserialization raises `ActiveRecord::RecordNotFound` and the job dies. With an id, the job can gracefully handle a missing record (`User.find_by(id: id)` and return early).
    - Payload size: passing ids keeps the serialized job small.

    So the pattern is `ProcessOrderJob.perform_later(order.id)`, and inside `perform` you look the record up and no-op if it's gone.
```
