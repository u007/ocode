- id: ruby-blocks-procvslambda-01
  answer: |-
    Two main differences: (1) Arity — lambdas check argument count strictly and raise ArgumentError on mismatch (missing args are not filled with nil, extra args are not dropped); non-lambda Procs do not, so missing args become nil and extra args are ignored. (2) return semantics — in a lambda, `return` exits the lambda and returns to its caller; in a Proc, `return` tries to return from the enclosing method where the Proc was created, raising LocalJumpError if that method has already returned. (Related: `break`/`next` also behave differently.)
- id: ruby-blocks-yield-02
  answer: |-
    `yield` invokes the block passed to the current method at that point, passing arguments as the block's parameters and evaluating to the block's last expression. `block_given?` checks whether a block was supplied before yielding; without it, `yield` on a call with no block raises `LocalJumpError: no block given (yield)`. You can also give `yield` a default via `yield ... if block_given?`.
- id: ruby-blocks-ampblock-03
  answer: |-
    In `def m(&block)`, `&` captures the caller's block into a Proc object bound to the local variable `block`, so the method can call `block.call`, store it, or pass it onward. In a call like `arr.map(&:to_s)`, `&` converts its operand to a block by calling `to_proc`; `Symbol#to_proc` turns `:to_s` into a Proc equivalent to `{ |x| x.to_s }`, so each element gets `to_s` called on it. Any object implementing `to_proc` works with `&`.
- id: ruby-blocks-create-04
  answer: |-
    Create a lambda with `lambda { |x| x * 2 }` or the stabby syntax `->(x) { x * 2 }` (both produce a Proc with `lambda? == true`). Non-lambda Procs come from `Proc.new { ... }` or `proc { ... }`. Invoke a Proc/lambda with `.call(args)`, `.args` (i.e. `[]`), or `===` (used in case/when); if passed as a block with `&`, it can also be invoked via `yield` in the receiving method.
- id: ruby-modules-includeextendprepend-01
  answer: |-
    `include M` inserts M into the class's ancestor chain after the class itself (before the superclass); M's instance methods become instance methods of the class. `extend M` adds M to the singleton class of the receiver, so M's methods become singleton methods on that object — for a class, that means class methods. `prepend M` inserts M before the class in the ancestor chain, so M's methods take precedence over the class's own methods and `super` inside M reaches the class's method. Ancestor order is: prepended modules (most recent first), the class, included modules (most recent first), superclass chain.
- id: ruby-modules-ancestors-super-02
  answer: |-
    `super` calls the method of the same name found at the next step of the ancestor chain after the current method's owner — i.e. the method being overridden. Bare `super` forwards the original arguments; `super()` forwards none; `super(args)` passes new arguments. Included modules sit between the class and its superclass in the ancestor chain, with the last included module first, so lookup goes: class -> included modules -> superclass (and its included modules) -> ... -> Object/Kernel/BasicObject, then `method_missing`. A `super` from a class's method enters the included module; a `super` inside a module continues to the next module or the superclass.
- id: ruby-modules-namespace-03
  answer: |-
    Modules act as namespaces for constants and methods to avoid global name collisions (e.g. `MyApp::Parser`, `Math::PI`). Define callable module functions either with `def self.foo(...)` (singleton method on the module), with `module_function` (subsequent instance methods are copied as module singleton methods and made private instance methods; `module_function :foo` for specific names), or `extend self` on the module.
- id: ruby-modules-refinements-04
  answer: |-
    Reopening a class monkey-patches it globally, changing behavior for all code in the process. Refinements (`module M; refine String do ... end; end`) scope such extensions to a lexical scope (a file or a class/module body) after activation with `using M`; they are not visible elsewhere or in unrelated code, and `using` cannot be called inside a method. Within the active scope, refined methods take precedence over the original class methods and over included modules. This limits collateral damage from extending core or third-party classes.
- id: ruby-objects-methodmissing-01
  answer: |-
    When normal method lookup fails, Ruby calls `method_missing(name, *args, &block)` on the receiver; returning a value makes the call succeed, and calling `super` preserves the standard `NoMethodError` for names you don't handle. It enables proxies, delegation, and dynamic attribute APIs. Defining `respond_to_missing?(name, include_private = false)` is required so `respond_to?`, `method`, and `public_method` reflect those handled names — otherwise reflection says the object does not respond to them even though calls work.
- id: ruby-objects-send-02
  answer: |-
    `send(:name, *args)` invokes the method named by a Symbol or String, passing arguments and the block, bypassing visibility restrictions so private and protected methods can be called; it also falls through to `method_missing`. `public_send` invokes only public methods and raises `NoMethodError` for private or protected ones. They differ precisely when the target method is non-public: `send` allows it, `public_send` refuses.
- id: ruby-objects-attr-03
  answer: |-
    `attr_reader :x` generates a getter `x`; `attr_writer :x` generates `x=`; `attr_accessor :x` generates both. `define_method(:name) { |args| ... }` defines a real instance method dynamically from a block (or from a Method/UnboundMethod), closing over surrounding local variables, and can be combined with `private :name`; it avoids string eval and is a core metaprogramming tool for generating methods at runtime.
- id: ruby-objects-visibility-04
  answer: |-
    `private` methods can only be called with an implicit receiver from within the defining object's instance methods (since Ruby 2.7 `self.foo` is allowed for private methods, but `other.foo` is not; `obj.foo` raises NoMethodError). `protected` methods can be called with an explicit receiver when that receiver is an instance of the same class or a subclass of the caller's class — useful for methods like `same_age?(other)` that access another instance's internal state. Neither is callable from arbitrary outside code.
- id: ruby-enumerable-include-01
  answer: |-
    Implement `each` (yield each element in turn; conventionally return `self`). Including `Enumerable` then supplies dozens of traversal, filtering, searching, sorting, and aggregation methods built on `each`: `map`/`collect`, `select`/`filter`, `reject`, `find`, `any?`/`all?`/`none?`, `count`, `reduce`/`inject`, `sum`, `sort`, `min`/`max`, `group_by`, `each_with_index`, `take`, `first`, `zip`, `to_a`, and more.
- id: ruby-enumerable-reduce-02
  answer: |-
    `reduce`/`inject` folds the collection into one result by handing an accumulator and each element to a block (or a symbol naming a binary method), e.g. `nums.reduce(0) { |acc, n| acc + n }` or `nums.sum`. Without an explicit initial value the first element is the accumulator (empty collection returns nil). `each_with_object(initial)` passes the same object plus each element and returns that object afterwards, so it is a better fit when building a mutable container such as a Hash, Array, or String: you mutate the accumulator instead of returning it every iteration, avoiding the risk of the block's return value replacing it.
- id: ruby-enumerable-lazy-03
  answer: |-
    `.lazy` wraps an Enumerable in `Enumerator::Lazy` so subsequent chain operations (`map`, `select`, `take`, etc.) are evaluated on demand, one element at a time, instead of materializing intermediate arrays. This makes large or infinite sequences practical — e.g. `(1..).lazy.select(&:even?).map { |n| n * n }.take(5).to_a` — avoids huge intermediate allocations, and lets `take`/`find` short-circuit without processing the whole source. Call `to_a`, `first`, or `force` to realize the values.
- id: ruby-enumerable-comparable-04
  answer: |-
    `include Comparable` and implement `<=>` returning a negative number, 0, or a positive number (or `nil` if incomparable) for `self` versus `other`. That supplies `<`, `<=`, `==`, `>`, `>=`, `between?`, and `clamp`, and makes instances work with `sort`, `min`, `max`, and `sort_by` (via `<=>`, with `==` conventionally consistent with `eql?`/`hash` if used as hash keys).
- id: ruby-metaprogramming-singleton-01
  answer: |-
    Every Ruby object has a singleton class (eigenclass): an anonymous class in that object's lookup chain holding methods defined only on that object, whose superclass is the object's class (for a class object, its singleton class's superclass is the superclass's singleton class). `class << self` inside a class body opens the singleton class of `self` (the class object itself); methods defined there are class methods, equivalent to `def self.foo`, and can also hold class-level instance variables or `include`/`attr_accessor` declarations.
- id: ruby-metaprogramming-ivar-02
  answer: |-
    `instance_variable_get(:@name)` reads an instance variable by name at runtime (returns nil if unset), and `instance_variable_set(:@name, value)` creates or updates one; `instance_variables` lists their names. They are appropriate in metaprogramming, serializers, ORMs, delegation/proxy code, and tests where the variable name is computed dynamically or encapsulation cannot be used. Avoid them in ordinary code: they bypass the object's interface, so prefer `attr_accessor` or explicit methods.
- id: ruby-metaprogramming-definemethod-vs-mm-03
  answer: |-
    `define_method` creates real methods up front: they are visible in `instance_methods`, work with `respond_to?`, `method`, `super`, and access control, have normal call performance, and can close over local variables — but you must know the method names at definition time and defining many methods costs memory. `method_missing` handles arbitrary/unknown names with a single hook, ideal for proxies and dynamic APIs, but incurs a miss on each call, hides methods from reflection unless `respond_to_missing?` is implemented, and can mask typos unless unhandled names call `super`.
- id: ruby-metaprogramming-classnew-04
  answer: |-
    `Class.new` creates an anonymous class, optionally inheriting from a superclass and taking a block as the class body: `Point = Class.new(Object) { attr_accessor :x }`. An anonymous class has `name == nil` and can still be instantiated, but assigning it to a constant gives it that constant's name, makes it discoverable via `Object.const_get`/`inspect`, and keeps a stable reference so it is not garbage-collected.
- id: ruby-error-standarderror-01
  answer: |-
    Bare `rescue` catches `StandardError` and its descendants (RuntimeError, ArgumentError, TypeError, NoMethodError, IOError, etc.), i.e. ordinary recoverable application errors. `Exception` is the root of everything, including `SystemExit`, `SignalException`/`Interrupt` (Ctrl-C), `NoMemoryError`, `SystemStackError`, `LoadError`, and `SyntaxError`. Rescuing `Exception` catches those, swallowing exit requests and interrupts, hindering graceful shutdown, hiding fatal VM or programming errors, and breaking tools that rely on signals. If unavoidable, keep the scope tiny and re-raise.
- id: ruby-error-ensure-retry-02
  answer: |-
    `ensure` runs whenever the `begin` block finishes — on normal completion, on a raised exception, or on early `return`, `break`, or `throw` — making it the place for cleanup such as closing files or releasing locks. Its value is discarded unless it explicitly returns. `retry` inside a `rescue` restarts the `begin` block from the beginning (for method-level rescue, arguments are re-evaluated), useful for retrying transient failures, but it needs a bounded attempt counter to avoid infinite loops.
- id: ruby-error-custom-03
  answer: |-
    Define `class MyError < StandardError; end` (optionally adding attributes or a custom `initialize`), then `raise MyError, "message"` or `raise MyError.new("message")`. Forms of `raise`: `raise` with no args re-raises the current `$!` inside a rescue; `raise "msg"` raises `RuntimeError`; `raise ErrorClass` or `raise ErrorClass, "msg"`; `raise ErrorClass.new("msg")`; `raise exception_object` (can also pass a new message and backtrace: `raise e, "context", e.backtrace`). `fail` is an alias.
- id: ruby-error-elserescue-04
  answer: |-
    A `def` body can contain `rescue`/`else`/`ensure` directly without an explicit `begin`. The `else` clause runs only if the body completed without raising any exception, before `ensure`. It lets you separate success-path code from code guarded by that block's `rescue` clauses — notably, exceptions raised inside `else` are not caught by the same `rescue`.
- id: ruby-strings-symbols-01
  answer: |-
    Symbols are immutable, interned names: `:foo` always refers to the same object (`:foo.equal?(:foo)` is true) and is cheap to reuse, with no new allocation per occurrence. Strings are mutable sequences of characters; each literal normally creates a distinct object that can be changed in place (unless frozen). Use symbols for identifiers — hash keys, method names, enum-like values, labels; use strings for text, user input, concatenation, and interpolated content. Avoid converting untrusted input to symbols in older Rubies (symbols were once not garbage-collected).
- id: ruby-strings-frozen-02
  answer: |-
    `# frozen_string_literal: true` (as the first comment, after any shebang) makes every string literal in that file frozen, so in-place mutation raises `FrozenError`; it reduces allocations and prevents accidental mutation of shared literals. Subtlety: interpolated strings such as `"hi #{name}"` are still mutable (not frozen) even under this comment, because interpolation builds a new string at runtime; freeze them explicitly with `.freeze` if needed, or use `.dup` to get a mutable copy of a frozen literal.
- id: ruby-strings-quotes-03
  answer: |-
    Double-quoted strings process escape sequences (`\n`, `\t`, `\"`) and allow interpolation `#{expression}`, whose result is converted with `to_s` and inserted at runtime. Single-quoted strings are mostly literal: only `\\` and `\'` are escapes, and `#{...}` is not evaluated. Interpolation is the runtime substitution of expression results inside a double-quoted string literal, producing a new String.
- id: ruby-strings-percent-04
  answer: |-
    `%w[a b c]` produces an array of whitespace-separated Strings `["a", "b", "c"]`; `%i[a b c]` produces an array of Symbols `[:a, :b, :c]`. Any paired delimiter can be used (`%w(...)`, `%w{...}`, etc.). The uppercase variants `%W[...]` and `%I[...]` allow interpolation and full escape processing.
- id: ruby-collections-hashdefault-01
  answer: |-
    `Hash.new(0)` returns the same single default object `0` for missing keys without inserting them — fine for immutable defaults, though `h[k] += 1` works via assignment while `h[k] << x` would fail on an Integer. `Hash.new { |h, k| h[k] = [] }` invokes a default proc with the hash and missing key, storing a fresh Array for each key. The proc form matters for mutable defaults: `Hash.new([])` would share one array across all keys, and the block form lets you initialize per key (or return a value without storing).
- id: ruby-collections-kwargs-02
  answer: |-
    Before Ruby 3.0, trailing Hashes and keyword arguments were implicitly converted between each other, so `def m(a: 1)` and `m({a: 2})` blurred the distinction. Ruby 3 separated them: a Hash is positional, keywords are keywords, so passing a plain Hash where keywords are expected (or vice versa) raises `ArgumentError`. Pass a Hash as keywords with double splat: `m(**hash)`; capture keywords with `def m(**opts)`; `**nil` declares that a method accepts no keywords.
- id: ruby-collections-splat-03
  answer: |-
    In a method definition, `*args` collects surplus positional arguments into an Array and `**kwargs` collects keyword arguments into a Hash (bare `*` or `**` accepts and discards them). In a call, `*array` expands an Array into separate positional arguments and `**hash` expands a Hash into keyword arguments. They also work in array/hash literals, destructuring, and pattern matching; `*` uses `to_a`/`to_ary` conversion and `**` uses `to_hash`.
- id: ruby-collections-safenav-data-04
  answer: |-
    `&.` (safe navigation) calls a method on the receiver only when the receiver is non-nil, otherwise the expression returns nil instead of raising `NoMethodError`, allowing chains like `user&.address&.city`. `Data.define` (Ruby 3.2) creates an immutable value-object class from named attributes: `Point = Data.define(:x, :y); Point.new(x: 1, y: 2)`. Instances have readers, value-based `==`/`eql?`/`hash`, `to_h`, `deconstruct`/`deconstruct_keys` for pattern matching, and `with(x: 3)` to produce a copy with changed fields; unlike `Struct`, instances cannot be mutated.
