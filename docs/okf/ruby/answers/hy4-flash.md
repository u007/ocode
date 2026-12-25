- id: ruby-blocks-procvslambda-01
  answer: |-
    Two main differences:
    1. Argument checking: a lambda enforces arity strictly, raising ArgumentError on too few or too many arguments. A Proc is lenient: missing arguments become nil, extra arguments are ignored.
    2. `return` semantics: inside a lambda, `return` exits only the lambda. Inside a non-lambda Proc, `return` tries to exit the method in which the Proc was defined (raising LocalJumpError if that method has already returned).
    Related: `lambda`/`->` and `proc` (or `Proc.new`) create the respective objects; `lambda?` distinguishes them.
- id: ruby-blocks-yield-02
  answer: |-
    `yield` invokes the block implicitly passed to the current method, forwarding its arguments as the block's parameters and returning the block's value. The method need not name the block.
    If no block was passed, `yield` raises LocalJumpError. `block_given?` checks whether a block was supplied, so the method can guard the `yield`, skip optional block-dependent work, or supply a default behavior without crashing.
- id: ruby-blocks-ampblock-03
  answer: |-
    In `def m(&block)`, `&` captures the caller's block as a Proc object bound to the parameter `block`, which can be called with `block.call(...)`, stored, or passed onward with `&block`.
    In a call such as `arr.map(&:to_s)`, `&` converts the argument to a block: `:to_s.to_proc` produces a Proc that calls `to_s` on its first argument, and `&` turns that Proc into the block for `map`. It is shorthand for `arr.map { |x| x.to_s }`. `&` also converts any Proc into a block when calling a method.
- id: ruby-blocks-create-04
  answer: |-
    Creating a lambda: `lambda { |x| x * 2 }` or the stabby form `->(x) { x * 2 }`.
    Creating a Proc: `proc { |x| x * 2 }` or `Proc.new { |x| x * 2 }`; also `lambda` is a Proc with `lambda? == true`. Implicit blocks can be captured as a Proc with `def m(&blk); blk; end`.
    Invoking: `p.call(1)`, `p[1]`, or `p.yield(1)` (aliases for `.call`); an implicit block can be invoked with `yield(1)` or, if captured, `blk.call(1)`.
- id: ruby-modules-includeextendprepend-01
  answer: |-
    `include M`: mixes M's instance methods into the class as instance methods, inserting M into the ancestor chain after the class itself and before its superclass (`C.ancestors` = `[C, M, Superclass, ...]`). The class's own methods take precedence over M's.
    `extend M`: mixes M's methods into the receiver's singleton class, making them singleton methods of that object. For a class `C`, `extend M` creates class methods (`C.some_method`), and M appears in `C.singleton_class.ancestors`.
    `prepend M`: inserts M before the class in the ancestor chain (`[M, C, Superclass, ...]`), so M's methods override the class's own methods and can call the class's original method via `super`.
    With multiple includes/prepends, the most recently added module sits closest to the class (or at the very front for prepend).
- id: ruby-modules-ancestors-super-02
  answer: |-
    Method lookup walks `obj.singleton_class` (if any), then the object's class and its `ancestors` in order. `super` calls the method with the same name found at the next entry in that chain after the currently executing method. Bare `super` forwards the original arguments; `super(args)` passes explicit arguments; `super()` passes none.
    Included modules sit between the class and its superclass: a class's own method overrides an included module's method, which overrides the superclass's method. From the class's method, `super` enters the last-included module; from that module, `super` continues to earlier included modules, then the superclass, and so on up to Kernel/BasicObject. If nothing is found, Ruby calls `method_missing`.
- id: ruby-modules-namespace-03
  answer: |-
    Besides mixins, modules act as namespaces: they group constants, classes, and functions under a name (e.g. `module API; class Client; end; end`, referenced as `API::Client`), avoiding global name collisions. They also hold reusable "module functions" usable without an instance, like `Math.sqrt`.
    Ways to define a callable module function: `def self.foo; end` (or several inside `class << self`), `module_function` (makes following instance methods both private instance methods and singleton methods on the module), or `extend self` after defining instance methods. Callers use `MyModule.foo`.
- id: ruby-modules-refinements-04
  answer: |-
    Reopening a class (`class String; ... end`) monkey-patches it globally for the entire program, which can break unrelated code and libraries. Refinements limit the patch to a lexical scope: `module MyRefinement; refine String do def ... end end; end`, activated with `using MyRefinement` at top level of a file or inside a class/module body (`using` is not allowed inside a method).
    Once activated, the refined methods apply only in that lexical scope (and its nested scopes), not globally and not to methods defined in other files; they also take precedence over existing/global methods in that scope. This makes extensions predictable and local.
- id: ruby-objects-methodmissing-01
  answer: |-
    When normal method lookup fails, Ruby calls `method_missing(name, *args, &block)` on the receiver, letting the object synthesize behavior for dynamic names (e.g. `find_by_name`, proxy/delegation objects). Unhandled names should call `super` so the standard NoMethodError is raised with the original name.
    `respond_to_missing?(name, include_private = false)` must be overridden alongside it so `respond_to?` (and `method`, `respond_to?`-based duck typing, and delegation) reports true for those dynamic methods. Without it, the method works when called but the object claims not to respond to it, breaking code that checks before calling.
- id: ruby-objects-send-02
  answer: |-
    `send(name, *args)` dynamically invokes the method named by a Symbol or String at runtime, and it bypasses visibility: it can call private and protected methods.
    `public_send(name, *args)` respects visibility and raises NoMethodError for private/protected methods.
    They differ whenever the target method is non-public; use `public_send` for untrusted or external method names to avoid exposing private APIs, and `send` only when intentional access to private methods is required.
- id: ruby-objects-attr-03
  answer: |-
    `attr_reader :x` defines a getter `x` returning `@x`. `attr_writer :x` defines a setter `x=` assigning `@x`. `attr_accessor :x` defines both getter and setter. Multiple symbols can be passed to one declaration.
    `define_method(:name) { |args| ... }` defines a real instance method dynamically at runtime using a block (available on Module/Class), closing over surrounding local variables. It avoids string `eval`, creates a genuine method visible to `respond_to?`/`instance_methods` and usable with `super`, and is useful for generating methods in loops or from data.
- id: ruby-objects-visibility-04
  answer: |-
    `private` methods are restricted to implicit-receiver calls within the class's instance methods (since Ruby 2.7 `self.foo` is permitted for private methods, but `other.foo` is not). Historically no explicit receiver at all was allowed.
    `protected` methods may be called with an explicit receiver when that receiver is an instance of the same class or a subclass (e.g. `other.same_rank?(self)` inside an equality/comparison method), but not from outside the class family.
    So the key difference is explicit-receiver access from another instance of the same class: forbidden for `private`, allowed for `protected`.
- id: ruby-enumerable-include-01
  answer: |-
    Implement `each` so it yields each element in turn (conventionally returning `self`, or an Enumerator when called without a block). Include `Enumerable` in the class.
    In return you get a large set of traversal, searching, sorting, filtering, and aggregation methods built on `each`: `map`/`collect`, `select`/`find_all`, `reject`, `find`, `any?`, `all?`, `none?`, `reduce`/`inject`, `sort`, `sort_by`, `group_by`, `partition`, `each_with_index`, `take`, `drop`, `to_a`, `lazy`, and more.
- id: ruby-enumerable-reduce-02
  answer: |-
    `reduce`/`inject` folds a collection into one value by repeatedly applying a block to an accumulator and each element: `enum.reduce(init) { |memo, el| ... }`, `enum.reduce(:+)`, or `enum.reduce { |memo, el| ... }` (first element becomes the initial memo). The block's return value becomes the next memo.
    `each_with_object(obj)` passes the same object plus each element to the block and always returns that object. It is a better fit when mutating a container in place, e.g. `arr.each_with_object({}) { |x, h| h[x] = 1 }`, because you do not have to return the accumulator from every iteration and cannot accidentally reassign or lose it (unlike `reduce({}) { |h, x| h.merge(...) }`, which allocates a new hash each step).
- id: ruby-enumerable-lazy-03
  answer: |-
    `.lazy` wraps an Enumerable in an `Enumerator::Lazy`, making subsequent chain operations (`map`, `select`, `flat_map`, `take`, etc.) evaluate on demand, one element at a time, instead of building intermediate arrays at each step. Elements are only pulled as the final consumer (`to_a`, `force`, `each`, `first`) requests them.
    This matters for very large or infinite sequences: `(1..Float::INFINITY).lazy.select(&:even?).map { |n| n * 2 }.take(5).to_a` terminates and uses constant memory, whereas the eager chain would hang or exhaust memory trying to materialize the entire range.
- id: ruby-enumerable-comparable-04
  answer: |-
    `include Comparable` and implement `<=>` (the spaceship operator) returning a negative integer when `self < other`, 0 when equal, positive when `self > other`, or `nil` when incomparable.
    Comparable then derives `<`, `<=`, `==`, `>`, `>=`, `between?`, and `clamp` from `<=>`. Ruby's `sort`/`sort_by` also rely on `<=>`, so instances become sortable. Typically you check the other object's class/type in `<=>` and return `nil` otherwise.
- id: ruby-metaprogramming-singleton-01
  answer: |-
    Every Ruby object has a singleton class (eigenclass), a hidden class containing methods defined only on that one object; method lookup consults it before the object's class. Defining `def obj.foo` or `class << obj; def foo; end; end` adds `foo` to that object's singleton class.
    Inside a class body, `class << self` opens the class's own singleton class, so methods defined there are class methods on that class (equivalent to `def self.foo`), and you can also use `attr_accessor`, `include`, or `define_method` on that singleton class. Inherited class methods live in the singleton class's ancestor chain.
- id: ruby-metaprogramming-ivar-02
  answer: |-
    `instance_variable_get(:@foo)` reads an object's instance variable by name (Symbol or String) even without an accessor, returning nil if unset; `instance_variable_set(:@foo, value)` sets it dynamically and returns the value. The `@` prefix is required and invalid names raise NameError.
    They are appropriate in metaprogramming, serialization/marshalling, ORMs, frameworks, introspection, or tests where variable names are computed at runtime or must be accessed without a public API. In ordinary code, prefer explicit accessors/methods because these calls bypass encapsulation.
- id: ruby-metaprogramming-definemethod-vs-mm-03
  answer: |-
    `define_method` installs real methods into the class's method table at definition time: normal dispatch speed, visible to `respond_to?`, `method`, `instance_methods`, works with `super` and aliases, and can close over local variables. But the set of names must be known when defining them.
    `method_missing` handles arbitrary, open-ended names dynamically at call time (dynamic finders, proxies, fluent DSLs), but is slower per call, invisible to introspection unless `respond_to_missing?` is implemented, cannot participate in `super` cleanly, and risks swallowing typos if `super` is omitted.
    Prefer `define_method` when the method names are enumerable; reach for `method_missing` only for genuinely dynamic names, and always pair it with `respond_to_missing?` and a `super` fallback.
- id: ruby-metaprogramming-classnew-04
  answer: |-
    `Class.new` creates a new anonymous Class object, optionally taking a superclass and a block evaluated as the class body: `MyClass = Class.new(Parent) { def foo; :ok; end }`.
    Assigning the result to a constant gives the class a permanent name (`MyClass.name == "MyClass"`), makes it reachable by constant lookup, and keeps it from being garbage-collected; an unassigned `Class.new` has `name == nil` and can be used for throwaway or dynamically generated classes. The name is bound on first assignment to a constant; assigning a named class to a second constant does not rename it.
- id: ruby-error-standarderror-01
  answer: |-
    `Exception` is the root of the entire exception hierarchy, including non-application, VM, and process-control conditions: `SignalException`/`Interrupt` (Ctrl-C), `SystemExit` (`exit`), `NoMemoryError`, `SystemStackError`, `ScriptError` (`SyntaxError`, `LoadError`, `NotImplementedError`), and `SecurityError`.
    A bare `rescue` defaults to `StandardError`, which covers normal recoverable application errors. Rescuing `Exception` swallows interrupts and exit signals, hides syntax/load errors and fatal resource failures, can prevent the program from terminating cleanly, and makes debugging very difficult. Rescue `StandardError` or specific subclasses instead; only catch `Exception` at an outer boundary for logging/re-raising.
- id: ruby-error-ensure-retry-02
  answer: |-
    `ensure` runs whenever the `begin` block is exited: on normal completion, after a `rescue`, on an uncaught exception, and on `return`, `break`, or `throw` out of the block (only an abrupt process kill such as `exit!` or SIGKILL skips it). It is for cleanup like closing files or releasing locks; its value is normally not the block's return value, and an explicit `return` inside `ensure` is discouraged because it discards pending exceptions.
    `retry` inside a `rescue` clause re-executes the `begin` block from the top, allowing bounded retry loops (typically with a counter). Each attempt still triggers `ensure`. `retry` is valid only in a `rescue` (and in legacy `for`-loop iteration).
- id: ruby-error-custom-03
  answer: |-
    Define a custom exception by subclassing `StandardError` (or a more specific subclass): `class MyError < StandardError; attr_reader :code; def initialize(msg, code: nil); @code = code; super(msg); end; end`. Raise it with `raise MyError, "message"` or `raise MyError.new("message", code: 42)`.
    Forms of `raise`: `raise "msg"` (raises RuntimeError), `raise SomeException, "msg"`, `raise SomeException.new("msg")`, bare `raise` inside a rescue to re-raise the current exception preserving its backtrace, bare `raise` outside rescue (raises RuntimeError), and an optional third argument supplying a custom backtrace array (`raise MyError, "msg", caller`).
- id: ruby-error-elserescue-04
  answer: |-
    A method body can have implicit `begin` scope: `def m; ...; rescue; ...; end`.
    The `else` clause runs only if the `begin` body completed without raising an exception and without `return`/`break`. Execution order is: `begin` body → `rescue` (only on exception) → `else` (only on success) → `ensure` (always).
    Its purpose is to keep success-path code out of the `begin` body so exceptions it raises are not caught by that block's `rescue` clauses; they propagate to the caller instead.
- id: ruby-strings-symbols-01
  answer: |-
    A Symbol (`:name`) is an immutable, interned identifier: the same symbol text always refers to the same object (identity equality, stable `object_id`), and symbols are not allocated anew each time. A String (`"name"`) is mutable text, compared by content, with a new object created per literal evaluation (unless frozen).
    Typical use: symbols for hash keys, method/attribute names, enum-like labels, and DSL identifiers (fast, memory-efficient); strings for user-facing or mutable text that is concatenated, sliced, or modified. Convert with `to_sym` and `to_s`. Since Ruby 2.2 dynamically created symbols can be garbage-collected.
- id: ruby-strings-frozen-02
  answer: |-
    `# frozen_string_literal: true` as the first comment in a file freezes every string literal in that file, raising FrozenError on mutation attempts and letting Ruby deduplicate/reuse literals for less allocation. `# frozen_string_literal: false` explicitly turns it off; `.dup` or `+"..."` yields a mutable copy.
    Subtlety: interpolated strings (`"hello #{name}"`) are built at runtime as new, unfrozen String objects even under the magic comment, so they remain mutable unless explicitly `.freeze`d. Non-interpolated literals are the frozen ones; `frozen?` tells you which.
- id: ruby-strings-quotes-03
  answer: |-
    Double-quoted strings process escape sequences (`\n`, `\t`, `\\`, etc.) and allow interpolation (`#{...}`). Single-quoted strings are mostly literal: only `\\` and `\'` are escapes, so `\n` stays two characters and `#{x}` is literal text.
    String interpolation is `#{ruby_expression}` inside a double-quoted string: Ruby evaluates the expression, converts the result with `to_s`, and inserts it into the string, e.g. `"Hello, #{user.name}!"`.
- id: ruby-strings-percent-04
  answer: |-
    `%w[foo bar baz]` produces an Array of whitespace-separated Strings: `["foo", "bar", "baz"]` (escapes like `\ ` allow spaces inside words).
    `%i[foo bar baz]` produces an Array of Symbols: `[:foo, :bar, :baz]`.
    Delimiters are flexible (`%w(...)`, `%w{...}`, `%w/.../`, etc.). Uppercase `%W[...]` and `%I[...]` are the interpolated/escaped variants that also support `#{...}`.
- id: ruby-collections-hashdefault-01
  answer: |-
    `Hash.new(0)` supplies the same default value `0` for a missing key without inserting that key into the hash; it suits counters where you do `h[k] += 1` (which reads the default 0 and then stores `k => 1`).
    `Hash.new { |h, k| h[k] = [] }` uses a default proc invoked per missing key with the hash and key, creating and storing a fresh Array for each key. This matters for mutable defaults: `Hash.new([])` shares one Array across all missing keys, so `h[:a] << 1` would make `h[:b]` also return `[1]`, and merely reading `h[:a]` would not create the key. The block avoids shared-state bugs and lets the default depend on the key.
- id: ruby-collections-kwargs-02
  answer: |-
    Ruby 3.0 separates keyword arguments from a trailing positional Hash. Passing `foo(k: 1)` is no longer silently converted into a positional hash for methods that accept keyword arguments, and a plain hash `h = {k: 1}; foo(h)` is no longer auto-converted into keywords (it raises ArgumentError for `def foo(k:)` or `def foo(opts, **kw)`). Methods with no keyword parameters still treat `foo(k: 1)` as a final positional hash for compatibility.
    To pass a hash as keywords, use `foo(**h)`; to pass a hash explicitly as positional, pass `foo(h)` to a method with a positional parameter (or `foo({k: 1})`). Delegating methods should use `def foo(*args, **kwargs, &block)` and forward all three. Ruby 2.7 warned about these transitions before 3.0 enforced them.
- id: ruby-collections-splat-03
  answer: |-
    In method definitions: `*args` collects remaining positional arguments into an Array; `**kwargs` collects keyword arguments into a Hash; `&block` captures the block.
    In method calls: `*array` expands an Array (or object convertible via `to_a`/`to_ary`) into separate positional arguments; `**hash` expands a Hash into keyword arguments, and can also merge hashes inside literals (`{**defaults, **opts}`).
    Splat also works in array literals (`[*a, *b]`) and for "rest" elements in assignment and pattern matching (`first, *rest = arr`).
- id: ruby-collections-safenav-data-04
  answer: |-
    `&.` (safe navigation) calls a method only when the receiver is not `nil`; otherwise the expression short-circuits and returns `nil` instead of raising NoMethodError. `user&.address&.city` safely handles missing intermediates. It guards only `nil` (not `false`), and arguments are evaluated only if the receiver is non-nil.
    `Data.define` (Ruby 3.2) creates an immutable value-object class from named members: `Point = Data.define(:x, :y)`; `Point.new(1, 2)` or `Point.new(x: 1, y: 2)`. Instances are frozen and provide readers, value equality (`==`/`eql?`/`hash`), `to_h`, `with(x: 3)` for a modified copy, and `deconstruct`/`deconstruct_keys` for pattern matching; a block can add custom methods.
