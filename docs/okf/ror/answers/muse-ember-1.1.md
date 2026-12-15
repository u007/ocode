- id: ror-activerecord-01
  answer: |
    Yes. Since Rails 5, `belongs_to` is required by default (`belongs_to_required_by_default`), so a record with a nil or missing parent fails validation with "must exist"; `save` returns false and `save!` raises `ActiveRecord::RecordInvalid`. Make it optional with `belongs_to :parent, optional: true` (or change the global config, which is rarely advisable).
- id: ror-activerecord-02
  answer: |
    `has_many :through` uses an explicit join model, so the join can carry its own attributes, validations, callbacks, and associations, and other records can point at it (e.g. an Enrollment with a grade). `has_and_belongs_to_many` assumes a bare join table with just the two foreign keys and no join model, so it cannot hold extra data or behaviour. Reach for `has_many :through` by default; use HABTM only for a pure, attribute-free many-to-many.
- id: ror-activerecord-03
  answer: |
    `dependent: :destroy` instantiates each child and calls `destroy` on it, so child callbacks (and their own dependents) run — correct but slow. `dependent: :delete_all` issues one SQL DELETE for all children without instantiating them or running callbacks — fast, but can orphan grandchildren. `dependent: :nullify` leaves the children in place and sets their foreign key to NULL via UPDATE, running no destroy callbacks.
- id: ror-activerecord-04
  answer: |
    A uniqueness validation is a check-then-insert race: two concurrent requests can both pass validation before either commits, producing duplicates. You must also add a unique database index (`add_index :users, :email, unique: true`) so the database itself rejects the second insert. The validation is still useful for a friendly error message, but the index is the actual guarantee.
- id: ror-activerecord-05
  answer: |
    `normalizes :email, with: ->(value) { value.strip.downcase }` (Rails 7.1+) declares attribute normalization that runs on assignment, before validation. Unlike `before_save`, which is too late — validations like uniqueness and format see the raw value, so " A@x.com " and "a@x.com" look different — normalization happens early enough that validations, queries, and the stored value all see the cleaned value, and it applies even without saving.
- id: ror-querying-01
  answer: |
    `preload` loads the association with separate queries per association and stitches records together in Ruby — no JOIN, so no duplicate parent rows. `eager_load` always uses a single query with a LEFT OUTER JOIN, which can duplicate rows when joining a `has_many`. `includes` is the smart default: it preloads normally, but switches to `eager_load` (a JOIN) when the query references the associated table (e.g. in `where`/`references`), because then a JOIN is required to filter.
- id: ror-querying-02
  answer: |
    This is the N+1 query problem: 1 query for the posts plus 1 per post for its author. Fix it by eager loading in the controller: `@posts = Post.includes(:author)`, which loads all authors in one (or two) additional queries instead of one per post.
- id: ror-querying-03
  answer: |
    `find(id)` returns a single record and raises `ActiveRecord::RecordNotFound` when nothing matches. `find_by(conditions)` returns the first matching record or nil (and `find_by!` raises instead). `where(conditions)` always returns an `ActiveRecord::Relation` — lazy and chainable — which is simply empty when nothing matches and never raises or returns nil.
- id: ror-querying-04
  answer: |
    `pluck` generates `SELECT email FROM users` and returns an array of strings, without instantiating a `User` object per row or loading any other columns. `map(&:email)` instantiates every full user record and loads all attributes just to read one column — far more memory and CPU for the same result.
- id: ror-callbacks-transactions-01
  answer: |
    `after_save` runs inside the transaction, before commit. If the transaction later rolls back, you've already sent an email or charged an API for a record that doesn't exist. `after_commit` runs only after the transaction successfully commits, so external side effects act on durably persisted data.
- id: ror-callbacks-transactions-02
  answer: |
    The non-bang forms report failure quietly: `save` returns false and `create` returns an unsaved record with `errors` populated. The bang forms raise on failure: `save!`/`create!` raise `ActiveRecord::RecordInvalid` (and roll back the transaction). Use non-bang when handling invalid user input; use bang when failure is exceptional and should abort loudly.
- id: ror-callbacks-transactions-03
  answer: |
    Raise `ActiveRecord::Rollback` inside the block. It is special: the transaction reverts all changes but the exception is swallowed by the transaction block rather than propagating to the caller (and raising it is not logged as an error). Any other exception also rolls back, but propagates. Note `raise ActiveRecord::Rollback` also makes the transaction block's return value nil/false-ish rather than signalling an error to the caller.
- id: ror-callbacks-transactions-04
  answer: |
    On create: `before_validation`, `after_validation`, `before_save`, `around_save` (wrapping), `before_create`, `around_create` (wrapping), `after_create`, `after_save`, then `after_commit`. Heavy callbacks are a smell because ordering is implicit and invisible at the call site, side effects fire surprisingly on every save (including bulk/console operations), they're hard to test in isolation, and they couple the model to unrelated concerns (mailers, APIs) that belong in services or jobs.
- id: ror-migrations-schema-01
  answer: |
    Use `change` when every command is automatically reversible (`create_table`, `add_column`, `add_index`, `rename_column`, etc.); Rails derives `down` by inverting them. Use explicit `up`/`down` when any step is irreversible or not auto-reversible — raw `execute` SQL, `remove_column` without its type, data backfills, or a `drop_table` — where you must write the reverse direction yourself (or make it irreversible deliberately).
- id: ror-migrations-schema-02
  answer: |
    `schema.rb` is a Ruby file describing tables/columns/indexes, loaded quickly by `db:schema:load`, but it's a lossy representation: database-specific details like check constraints, collations, expression/default details, views, functions and triggers may not round-trip. `structure.sql` is a raw SQL dump (via `pg_dump`) that preserves those database-specific features exactly. Switch to `structure.sql` when you rely on PostgreSQL-specific objects or constraints that `schema.rb` cannot represent.
- id: ror-migrations-schema-03
  answer: |
    Adding a non-concurrent index on a large table locks writes for the duration of the build — use `add_index ..., algorithm: :concurrently` with `disable_ddl_transaction!`. Renaming or removing a column breaks running code that still references it — use the expand-and-contract pattern: add the new column, backfill in batches, deploy code that writes both/read new, then remove the old column in a later deploy. (Adding a NOT NULL column with a default to a huge table has the same lock/rewrite hazard and should be null-add, backfill, then constrain.)
- id: ror-migrations-schema-04
  answer: |
    It adds a `post_id` bigint column to comments, an index on it (`index_comments_on_post_id`), and a foreign-key constraint referencing `posts.id` (plus `belongs_to`-friendly naming). You want both: the index makes lookups/joins and dependent checks fast, and the foreign key guarantees referential integrity at the database level — no comment can point at a nonexistent post, regardless of what application code does.
- id: ror-controllers-routing-01
  answer: |
    It creates the seven RESTful routes (eight method+path entries, since update accepts both PATCH and PUT): GET /photos → `index`, GET /photos/new → `new`, POST /photos → `create`, GET /photos/:id → `show`, GET /photos/:id/edit → `edit`, PATCH/PUT /photos/:id → `update`, DELETE /photos/:id → `destroy`, plus the named path helpers (`photos_path`, `photo_path`, `new_photo_path`, `edit_photo_path`, etc.).
- id: ror-controllers-routing-02
  answer: |
    Strong Parameters solve mass-assignment vulnerability: a request could otherwise set any attribute (e.g. `admin: true`) by submitting extra parameters. `require(:user)` asserts the `user` key exists and is a hash, raising `ParameterMissing` otherwise. `permit(:name, :email)` whitelists only those permitted scalar keys (nested hashes/arrays must be whitelisted too), silently dropping everything else before the result can be passed to `Model.new`/`update`.
- id: ror-controllers-routing-03
  answer: |
    `before_action` registers a filter method/proc that Rails runs before the action (honouring `only:`/`except:` and declaration order, with inherited filters running first). If a filter renders or redirects, Rails considers the request performed, halts the filter chain, and the action never runs — this is how authentication/authorization guards short-circuit. Merely returning false does not halt the chain in current Rails.
- id: ror-controllers-routing-04
  answer: |
    A `member` route acts on a single resource and includes its id: `member { post :publish }` in `resources :photos` gives POST /photos/:id/publish. A `collection` route acts on the whole collection with no id: `collection { get :search }` gives GET /photos/search. A successful API `create` should return 201 Created (ideally with a Location header for the new resource), reserving 200 OK for updates/reads.
- id: ror-controllers-routing-05
  answer: |
    Rails 8's generator (`rails generate authentication`) scaffolds a lean, self-owned auth system: User and Session models with migrations, `has_secure_password`, sign-up/login/logout and password-reset flows, a `current_user` helper and `require_authentication` before_action, and mailers — secure defaults with no extra gems and everything in your codebase to modify. Devise is a mature, feature-rich gem (confirmable, rememberable, trackable, OmniAuth, unlockable, etc.) but heavier and more indirect to customise; Rails 8's option suits apps that want the common 90% and full ownership of the code.
- id: ror-views-helpers-01
  answer: |
    Render a partial with locals via `<%= render partial: "post", locals: { post: @post } %>` (or `render "post", post: @post`), making `post` a local variable inside `_post.html.erb`. `render @posts` is collection rendering: Rails infers the `_post` partial from each element's class, renders it once per post passing the element as the `post` local (plus a `post_counter`), and concatenates the output — handy for homogeneous collections.
- id: ror-views-helpers-02
  answer: |
    `form_with` unifies the old `form_for` (model-bound: infers the URL, HTTP method, and field naming from the record) and `form_tag` (URL-bound, no model) into one helper. Since Rails 5.1 it generates a standard local (non-AJAX) form by default; remote/AJAX submission is opt-in via `local: false`.
- id: ror-views-helpers-03
  answer: |
    Rails embeds a per-session CSRF authenticity token in forms (a hidden `authenticity_token` field, plus meta tags for JavaScript), and `protect_from_forgery` verifies it on every non-GET request, rejecting requests without a valid token — a malicious cross-site form cannot know your session's token. `form_with` adds the hidden token field automatically, so you get protection with no manual work.
- id: ror-views-helpers-04
  answer: |
    The fix belongs in the controller (or a query object/scope on the model): `@posts = Post.includes(:author)`. Loading strategy is a data concern decided where the query is built, reusable by other callers, and testable there. Putting it in the view (calling queries or eager-loading while iterating) couples presentation to data access, repeats per-partial, and hides the query behaviour from the layer responsible for it.
- id: ror-concerns-services-01
  answer: |
    An `ActiveSupport::Concern` is a module specialised for extracting reusable behaviour (validations, associations, scopes, callbacks, class methods) into a mixin. Its `included do ... end` block is evaluated in the including class's context, so you can declaratively add class-level macros — `validates`, `has_many`, `scope` — at inclusion time, and it also supports a `class_methods` block. A plain module would need an awkward manual `self.included(base)` hook and can't declare class macros or inter-concern dependencies as cleanly.
- id: ror-concerns-services-02
  answer: |
    A service object is a plain Ruby class (PORO) encapsulating one use case, typically exposed through a single `.call` class method and instantiated per operation. Extract one when an operation spans multiple models, a transaction, external APIs, emails, or payments; when it has a meaningful domain name (e.g. `PlaceOrder`, `ImportUsers`); or when controller/model methods are ballooning. Simple CRUD, validations, and associations stay in the model.
- id: ror-concerns-services-03
  answer: |
    "Skinny controller, fat model": keep controllers to request handling (params, rendering, redirects) and put business logic, validations, scopes, and associations in models, where it's reusable and testable. Taken too far it produces a god model — one class accumulating unrelated domains, DB coupling, and business rules that don't belong to that entity — leading to merge conflicts, slow tests, and logic that should instead live in service objects or other plain Ruby classes.
- id: ror-concerns-services-04
  answer: |
    A concern is mixed into a class and augments that object's ongoing behaviour (methods, callbacks, associations) for as long as it lives — it's about what the host is/can do. A service object is not mixed in; it's invoked as a standalone, one-off operation that orchestrates other objects to accomplish a workflow and is then done — it's about doing a job now, not about the identity of any host class.
- id: ror-caching-jobs-01
  answer: |
    Russian-doll caching nests cached fragments: an outer fragment (e.g. a list) wraps inner fragments (e.g. each post), so when one inner record changes only its fragment is regenerated and the outer shell is reused. Using the record itself as the cache key works because Rails expands it to `model/id-updated_at` (cache key + version): touching/updating the record bumps `updated_at`, automatically changing the key and invalidating exactly that fragment, with no manual cache busting.
- id: ror-caching-jobs-02
  answer: |
    ActiveJob provides a unified Ruby interface for background jobs — enqueueing with `perform_later`, serialised arguments, named queues, retries/discarding, and instrumentation — decoupled from the execution backend. The queue adapter is that backend (Sidekiq, GoodJob, Solid Queue, Delayed Job, …): it handles persistence, workers, scheduling, and retries. The default async adapter runs jobs in-process threads and loses them on restart/deploy, so it is suitable for development only, not production.
- id: ror-caching-jobs-03
  answer: |
    Background delivery is at-least-once: retries, worker crashes, and redelivery can execute the same job more than once, and a naive job would double-charge, double-email, or double-create. Make it idempotent by guarding on state: perform a conditional/touch-safe state transition (e.g. only act if `processed_at` is nil, in a transaction), enforce uniqueness with a DB unique index on a natural/idempotency key, use upserts instead of blind creates, and pass a stable idempotency key to external APIs — so re-running converges to the same result.
- id: ror-caching-jobs-04
  answer: |
    `perform_later` serialises the job and enqueues it for a worker, returning immediately with a job instance; `perform_now` executes it synchronously in the current process and returns/raises its result. Pass the record's id rather than the record itself because job arguments must be cheaply serialisable, the record may change or be deleted between enqueue and execution, and the job should fetch fresh current state by id when it runs (a passed object risks stale attributes and bloated payloads).
