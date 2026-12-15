- id: ruby-blocks-procvslambda-01
  answer: |
    Two main differences: (1) Arity/argument handling: a lambda is strict — calling it with the wrong number of arguments raises ArgumentError. A non-lambda Proc is lax — missing arguments become nil and extra arguments are ignored/truncated. (2) `return` semantics: `return` inside a lambda returns from the lambda only, like a normal method. `return` inside a non-lambda Proc returns from the enclosing method (and raises LocalJumpError if there is no enclosing method, e.g. at top level). A lambda also reports `proc.lambda? == true`.
- id: ruby-blocks-yield-02
  answer: |
    `yield(args...)` invokes the block passed to the current method, passing args to the block's parameters; the block's result is yield's return value. If no block was given, yield raises LocalJumpError. `block_given?` (alias `iterator?`) returns true if the current method was called with a block, letting you guard `yield` and provide a default behavior when no block is present.
- id: ruby-blocks-ampblock-03
  answer: |
    In a definition, `def m(&block)` captures the caller's block as a Proc object bound to `block` (nil if none was given), which you can then `.call`, store, or pass on. In a call argument, `&expr` is a block conversion: it calls `to_proc` on expr (or uses it directly if it is a Proc) to make a block. `arr.map(&:to_s)` uses Symbol#to_proc: `&:to_s` is shorthand for `{ |x| x.to_s }`, so map calls `to_s` on each element.
- id: ruby-blocks-create-04
  answer: |
    Lambdas: `lambda { |x| ... }`, the stabby-arrow literal `->(x) { ... }` (also `-> { ... }`), `proc`'s lambda variant is not one — `proc { }` makes a non-lambda Proc. Procs: `Proc.new { |x| ... }`, `proc { |x| ... }`, passing an existing block via `&block`, `method(:name)` (a Method, callable like a Proc), and `Symbol#to_proc` e.g. `&:upcase`. Invocation: `.call(args)`, sugar `[]`, `===`, and `yield` for the implicit block passed to a method.
- id: ruby-modules-includeextendprepend-01
  answer: |
    `include(M)` inserts M into the class's ancestor chain just below the class itself and above its superclass: `Class.ancestors` becomes `[C, M, Super, ...]`. Instances get M's instance methods, and lookup order is C's own methods, then M, then superclass. `extend(M)` adds M's instance methods to the receiver's singleton class, making them available as "class"/singleton methods on that one object (extending a class gives it class methods); the chain is affected only in the singleton ancestors. `prepend(M)` inserts M before the class in the ancestor chain: `[M, C, Super, ...]`, so M's methods run first and `super` inside M reaches C's own method.
- id: ruby-modules-ancestors-super-02
  answer: |
    Method lookup walks the receiver's ancestor chain (its class and singleton class, prepended/included modules, then superclasses, up to BasicObject) looking for the first definition of the method name. `super` continues that walk starting just after the class/module where the currently executing method was defined, invoking the next implementation of the same-named method found there; bare `super` forwards the original arguments, `super(...)` or `super()` passes explicit/none. Included modules sit in the chain below their includer, so included methods override the superclass's but are overridden by the class's own methods, and `super` in the class reaches the included module.
- id: ruby-modules-namespace-03
  answer: |
    Besides mixins, modules are used as namespaces to group related classes/methods/constants under a name without instantiation, e.g. `module Geometry; class Point; end; end`. A callable module function is defined as a singleton method: `def self.foo; end` inside the module, called as `Geometry.foo`. Alternatively `module_function` makes the following instance methods both private instance methods and public singleton-class copies.
- id: ruby-modules-refinements-04
  answer: |
    Reopening a class ("monkey-patching") changes that class globally for the whole process, affecting all code. Refinements solve this by scoping the patch lexically: a `refine(SomeClass) { ... }` block defines methods that only take effect where the refinement is activated. Activation is not global — you call `using RefinementModule` at the top of a file, class, or module body (or `refine` inside a module then `using` it), and it applies only from that point in that lexical scope. Ideal for patching core classes locally without polluting other code.
- id: ruby-objects-methodmissing-01
  answer: |
    When a method call (via normal dispatch) finds no method with that name anywhere in the lookup chain, Ruby calls `method_missing(name, *args, **kwargs, &block)` on the receiver. The default implementation raises NoMethodError; overriding it lets an object fabricate/respond to arbitrary methods dynamically (delegators, dynamic finders, etc.). You should also define `respond_to_missing?(name, include_private)` to return true for the names you handle, because `respond_to?` normally checks for real methods — without it, `respond_to?`, `obj.method(:x)`, duck-typing checks, and libraries relying on respond_to? would wrongly report the object has no such method.
- id: ruby-objects-send-02
  answer: |
    `obj.send(:name, *args)` performs a dynamic method call by name (Symbol or String), including private and protected methods — it bypasses visibility. `obj.public_send(:name, *args)` is identical except it respects visibility and raises NoMethodError for private/protected methods. Use `public_send` for normal dynamic dispatch; use `send` only when you deliberately need to invoke a non-public method.
- id: ruby-objects-attr-03
  answer: |
    `attr_reader :x` defines `x` returning `@x`; `attr_writer :x` defines `x=` setting `@x`; `attr_accessor :x` defines both. They accept multiple names. `define_method(name) { ... }` defines a method programmatically where the name may be a String/Symbol computed at runtime and the body is a block (closure over local variables) — essential for metaprogramming loops that generate many methods, where `def` (which needs a literal name) cannot be used.
- id: ruby-objects-visibility-04
  answer: |
    `private` methods cannot be called with an explicit receiver at all (historically not even `self.foo`; since Ruby 2.7 `self.foo` with no other receiver and no arguments is allowed for private methods), which enforces internal-only interaction. `protected` methods also cannot be called from outside the class family, but they may be called with an explicit receiver when the receiver is an instance of the same class (or a subclass) as the caller — e.g. `other_instance.protected_method` inside the class is legal, enabling comparison/peer methods like a custom `==`. Private is the stricter default choice.
- id: ruby-enumerable-include-01
  answer: |
    You only have to implement `each` that yields each element in turn (respecting no-arg and returning an Enumerator when no block is given, by convention). Including `Enumerable` then provides map, select, reject, sort, min/max, any?/all?/none?, count, reduce/inject, zip, flat_map, group_by, sum, etc., all implemented on top of your `each`.
- id: ruby-enumerable-reduce-02
  answer: |
    `reduce`/`inject` folds a collection into a single accumulator: `coll.reduce(init) { |acc, elem| ... }`, repeatedly combining each element into acc, starting from init (or the first element / a symbol-named operator like `reduce(:+)` if omitted). Use it to compute a single aggregate (product, concatenation). `each_with_object(init) { |elem, obj| ... }` is a better fit when you are building/mutating a given object (typically a Hash) rather than producing a pure new accumulator each step — e.g. counting/grouping: it passes the same object each iteration, doesn't require returning it, and reads more clearly than nesting mutation inside reduce.
- id: ruby-enumerable-lazy-03
  answer: |
    `.lazy` converts an Enumerator/Enumerable chain into an Enumerator::Lazy, where intermediate operations (map, select, etc.) are not executed immediately but recorded, and evaluation happens only when a terminating operation (first, take, force, to_a, grep, min/max...) demands values — and then only as many as needed. This avoids building intermediate arrays for every step and, crucially, makes infinite sequences usable: `(1..).lazy.select(&:even?).first(3)` terminates, whereas the eager version would hang forever trying to process the whole infinite collection.
- id: ruby-enumerable-comparable-04
  answer: |
    `include Comparable` and define `<=>` (the spaceship operator) in your class to return -1, 0, or 1 (or nil if incomparable) comparing self with other on the relevant attribute(s). Comparable derives `<`, `<=`, `==`, `>`, `>=`, `between?`, and `clamp` from `<=>`; sorting (`sort`, `min`, `max`) works via `<=>` through Enumerable/Array, so defining `<=>` in terms of your sort key makes instances fully sortable and comparable.
- id: ruby-metaprogramming-singleton-01
  answer: |
    Every object has a singleton class (eigenclass): a unique, unnamed subclass-like class belonging to that one object, sitting at the head of its lookup chain, holding that object's singleton methods and `def self.` methods. `class << self` inside a class body reopens the class's own singleton class, so methods defined inside it (`def foo`) become class methods of the enclosing class, and `attr_reader`-style definitions there create class-level accessors over the class object's instance variables — the classic way to define class methods and class-level state without writing `self.` everywhere.
- id: ruby-metaprogramming-ivar-02
  answer: |
    `instance_variable_get(:@name)` reads and `instance_variable_set(:@name, value)` writes an instance variable by name given as a Symbol/String, returning the value set. They are appropriate in metaprogramming/reflection when the variable name is dynamic (computed at runtime, not a literal in the source), or when building generic tools (serialization, OpenStruct-like objects, delegation) that must introspect variables they didn't declare. They bypass lexical/encapsulation conventions, so prefer normal `@var` access in ordinary code.
- id: ruby-metaprogramming-definemethod-vs-mm-03
  answer: |
    `define_method` creates real, discoverable methods up front: `respond_to?` works, `Method#parameters`/arity are available, debuggers and `method(:x)` see them, and call dispatch is fast — but you must enumerate every method name in advance, which fails for unbounded/pattern-based names and costs memory for thousands of generated methods. `method_missing` handles any name lazily at call time (great for infinite or pattern-derived names like `find_by_*`), but incurs per-call overhead, is invisible to `respond_to?` unless you also implement `respond_to_missing?`, and is harder to debug/introspect.
- id: ruby-metaprogramming-classnew-04
  answer: |
    `Class.new` creates a new anonymous Class object, optionally taking a superclass (`Class.new(Superclass)`) and a block that is class_eval'd in its body to define methods/constants. Assigning the result to a constant (`Foo = Class.new { ... }`) names the class: `Foo.name` becomes "Foo", it gets a proper constant path for lookup and error messages/inspect output, and it becomes referable by that constant everywhere. Until assigned, the class is anonymous with `name == nil`.
- id: ruby-error-standarderror-01
  answer: |
    A bare `rescue`/`rescue => e` rescues only StandardError and its subclasses — the recoverable, application-level errors. `Exception` is the root class that also includes non-StandardError fatal conditions: SystemExit, SignalException (Interrupt), NoMemoryError, ScriptError (SyntaxError, LoadError), SystemStackError. Rescuing Exception would swallow program-termination signals, out-of-memory/stack-overflow, and syntax/load failures that you cannot meaningfully recover from, preventing clean shutdown and hiding fatal bugs. Rescue as narrowly as possible, and let Exception propagate.
- id: ruby-error-ensure-retry-02
  answer: |
    `ensure` runs unconditionally when control leaves the begin block by any path — normal completion, exception (handled or not), `return`, `break`, or `next` — before leaving, which makes it the place for cleanup (closing files/connections, releasing locks). `retry` (valid inside a rescue handler) re-executes the entire begin block from the start, re-running the protected code; it is for transient-failure retries and must be guarded by a counter/condition or it will loop forever.
- id: ruby-error-custom-03
  answer: |
    Define `class MyError < StandardError; end` (subclass StandardError unless you need fatal semantics), optionally adding attributes or a custom initializer. Raise with forms: `raise "message"` (RuntimeError with that message); `raise MyError` (instantiates with default message); `raise MyError, "message"`; `raise MyError, "message", backtrace_array`; `raise exception_instance`; and `raise MyError, "msg", cause: other_error` to set `cause` explicitly (otherwise cause is set automatically when raised inside a rescue). `fail` is an alias of `raise`.
- id: ruby-error-elserescue-04
  answer: |
    A method (and block) body has an implicit begin, so you can write `rescue`, `ensure`, and `else` directly in a `def` without wrapping in begin/end; `retry` there likewise restarts the body. The optional `else` clause runs only if the protected body completes with no exception, after the body and before `ensure`, and its value/return semantics apply — useful for code that should run only on success (e.g. committing results, logging success) and that must not run if an exception was raised or control left via return.
- id: ruby-strings-symbols-01
  answer: |
    A Symbol (`:name`) is an immutable, interned identifier: all symbols with the same content are the identical object (`:a.equal?(:a)` is true, same object_id), never mutated; they are meant for names — method names, hash keys, identifiers. A String (`"name"`) is a mutable sequence of characters: each literal normally creates a distinct object, it can be mutated in place (`<<`, `gsub!`, `[]=`, `upcase!`), and it represents text data/content. Symbols suit needles/keys/options; strings suit user text you may modify. (Modern Ruby garbage-collects unused dynamic symbols, so the old "symbol memory leak" concern is largely historical.)
- id: ruby-strings-frozen-02
  answer: |
    `# frozen_string_literal: true` as a magic comment on the first line(s) of a file makes every string literal in that file frozen (immutable) and de-duplicated (identical literals may share one object): attempting `<<`, `concat!`, `upcase!` etc. on it raises FrozenError. Subtlety: a string built by interpolation `"#{expr}..."` is created fresh at runtime and is NOT frozen even under this comment (only the literal fragments are), so interpolated results remain mutable — when you need a mutable literal, use `+"literal"` or `.dup`.
- id: ruby-strings-quotes-03
  answer: |
    Double-quoted strings support interpolation `#{expr}` (evaluates expr and inserts its `to_s`) and escape sequences (`\n`, `\t`, `\"`, `#{}` to escape). Single-quoted strings are literal: no interpolation and only `\\` and `\'` are escapes, so `'#{x}'` is the five characters. Heredocs `<<~SQL ... SQL` behave like double-quoted strings. Interpolation lets you embed computed values (and nested quotes) directly into a string.
- id: ruby-strings-percent-04
  answer: |
    `%w[...]` produces an Array of Strings split on whitespace, without needing quotes per element, e.g. `%w[red green blue]` → `["red","green","blue"]`; delimiters may be `()`, `{}`, `<>`, `[]`, or any paired/non-paired character like `|`. `%i[...]` is the symbol equivalent producing an Array of Symbols, `%i[red green]` → `[:red, :green]`. Uppercase `%W`/`%I` additionally allow interpolation (and embedded whitespace handling), lowercase does not.
- id: ruby-collections-hashdefault-01
  answer: |
    `Hash.new(0)` returns the same default object for any missing key, without storing it: reading `h[:missing]` gives 0 but doesn't add the key. `Hash.new { |h, k| h[k] = [] }` runs the block on each missing-key access, passing the hash and key, so the block can create and store a fresh per-key value. The difference matters because (a) with a mutable default value like `Hash.new([])` (or the shared array from a naive default) all missing keys share one object, so mutating one corrupts all; (b) the block form enables auto-vivification/grouping (counting, `h[k] ||= ...`, building per-key arrays) which the plain default cannot do, since it neither stores nor creates distinct objects per key.
- id: ruby-collections-kwargs-02
  answer: |
    Ruby 3.0 separated positional Hash arguments from keyword arguments: `def foo(name:, age:)` now requires keyword syntax, and a plain trailing Hash is no longer auto-converted to keywords (and keywords are no longer auto-converted to a trailing Hash), eliminating the longstanding ambiguity. To pass an existing hash as keywords you must double-splat it: `foo(**hash)`, which expands the hash into keywords (and fails if keys don't match). Conversely, to collect keywords in a definition use `def foo(**kwargs)` / `**nil` to forbid them, and method forwarding uses `...`/`ruby2_keywords` for legacy compatibility.
- id: ruby-collections-splat-03
  answer: |
    Splat `*`: in a definition, `def m(*args)` collects all extra positional arguments into an Array `args` (with `*` also usable mid-parameter-list for "rest" args); in a call/literal, `m(*array)` expands an array (or range) into separate positional arguments, and in array literals it splices elements. Double-splat `**`: in a definition, `def m(**kwargs)` collects keyword arguments into a Hash (with `**nil` meaning "no keywords accepted"); in a call, `m(**hash)` expands a hash into keywords; in hash literals, `{ **hash, a: 1 }` merges hash entries. Forwarding a block+args+kwargs together is `...` in definitions / `(*args, **kwargs, &block)` re-splat.
- id: ruby-collections-safenav-data-04
  answer: |
    Safe navigation `&.` calls a method only if the receiver is not nil; if the receiver is nil the entire chain short-circuits to nil without calling methods or evaluating further arguments in that chain, e.g. `user&.profile&.name` instead of nil-checks. It only checks nil (false counts as present). `Data.define` (Ruby 3.2) creates an immutable value-object class (like a frozen Struct): `Point = Data.define(:x, :y)` gives keyword-only initialization `Point.new(x: 1, y: 2)`, readers (no writers), value equality/`eql?`/`hash`, deconstruction for pattern matching, `to_h`, and `with(**changes)` returning a modified copy; instances are frozen.
