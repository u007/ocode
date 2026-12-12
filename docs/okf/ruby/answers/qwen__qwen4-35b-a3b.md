# ruby knowledge benchmark — answers
# Model: openrouter/qwen/qwen4-35b-a3b   (provider-stripped id: qwen/qwen4-35b-a3b)
# CLOSED-BOOK via ocode run, tools denied, empty scratch cwd. corpus_rev 1.

```yaml
- id: ruby-blocks-procvslambda-01
  answer: |
    Two main behavioral differences:
    1. Arity checking: a lambda checks arity strictly — calling it with the wrong number of arguments raises ArgumentError. A non-lambda Proc is lenient: extra arguments are ignored and missing ones become nil.
    2. `return`: inside a lambda, `return` returns from the lambda. Inside a non-lambda Proc, `return` returns from the enclosing method (and raises LocalJumpError if there is no enclosing method to return from).

    (Also observable via `lambda?`, and by how they're created: `lambda`/`->` vs `proc`/`Proc.new`.)

- id: ruby-blocks-yield-02
  answer: |
    `yield` transfers control to the block passed to the currently executing method, evaluates the block's body in the method's context, and its value becomes the block's return value. It can pass arguments (`yield(1, 2)`), which the block's parameters receive.

    `block_given?` returns true/false for whether a block was actually passed at call time. Checking it before `yield` protects against `LocalJumpError` ("no block given (yield)") when the method is called without a block. An equivalent guard is a block parameter: `def m(&blk); blk.call if blk; end`.

- id: ruby-blocks-ampblock-03
  answer: |
    `&` has two distinct uses here:

    - Parameter position, `def m(&block)`: declares a block parameter. If a block was passed, `block` is bound to a Proc object (nil otherwise). This lets you store the block, inspect it, pass it along (`other(&block)`), or call it explicitly (`block.call`).
    - Call position, `arr.map(&:to_s)`: converts the object to a block by calling `to_proc` on it. `Symbol#to_proc` returns a proc that sends the symbol as a method to each element, so `arr.map(&:to_s)` is shorthand for `arr.map { |x| x.to_s }`. Any object responding to `to_proc` works (e.g. `&method(:puts)`), and `&nil` is allowed (no block passed).

- id: ruby-blocks-create-04
  answer: |
    Creating a lambda:
    - `l = lambda { |x| x + 1 }`
    - `l = ->(x) { x + 1 }` (stabby lambda)
    - `m = method(:puts)` — a Method converted to a proc via `&`

    Creating a non-lambda Proc:
    - `p = proc { |x| x + 1 }`
    - `Proc.new { |x| x + 1 }` — requires a block; discouraged outside a method body (its exact deprecation status I'm not fully certain of)
    - `pr = :to_s.to_proc` / `obj.to_proc`
    - Inside a method, `def m(&b)` captures the passed block as a Proc

    Invoking:
    - `l.call(1)` or `l[1]` — both `call` and `[]` work on Procs and lambdas
    - Inside a method, `yield` / `yield(1)` runs the passed block
    - Passing along: `array.map(&l)`, `other(&blk)`
    - `instance_exec` / `class_exec` run a block with `self` rebound

    Note: a lambda invoked with wrong arity raises ArgumentError; a Proc does not.

- id: ruby-modules-includeextendprepend-01
  answer: |
    - `include M` in class C: M's instance methods become instance methods of C's instances. Ancestors become `[C, M, superclass, ...]` — M sits just above C and below the superclass. Lookup happens through the instance's class chain.
    - `extend M`: adds M's instance methods as singleton methods of one specific object (`obj.extend(M)`), i.e. M is mixed into that object's singleton class. It affects one object, not the class.
    - `prepend M`: M's methods are inserted *before* C in the ancestor chain — `[M, C, superclass, ...]` — so M can override C's methods and use `super` to reach them.

    `include` and `prepend` both affect all instances; the difference is ordering. `extend` is per-object.

- id: ruby-modules-ancestors-super-02
  answer: |
    `super` (no parentheses) calls the same-named method found next in the receiver's ancestor chain, *above* the method currently executing, forwarding all arguments and the block. `super()` calls the parent method with zero arguments; `super(a, b)` forwards explicit arguments.

    Lookup skips the current method's own definition and continues upward: class, then included modules in reverse inclusion order, then superclass, and so on. If nothing is found it raises NoMethodError (unless `method_missing` handles it).

    Because included modules sit between the class and its superclass, a module method's `super` goes to the next module or class in that chain — which is how `include` and `prepend` chains cooperate (a prepended module can call `super` into the class, and the class's `super` continues past it).

- id: ruby-modules-namespace-03
  answer: |
    The other primary use is namespacing: grouping constants and classes under a module to avoid name collisions and express ownership, e.g. `module Net; class HTTP; end; end` gives `Net::HTTP`.

    Callable module function: `def self.foo ... end` defines a singleton method on the module, callable as `Mod.foo` — but it is not available to classes that `include` the module. To get both a module function and a mixin method, use:
    - `module_function :foo` — defines a public singleton method and a private instance-method copy
    - `extend self` — all instance methods become module methods while still usable as a mixin
    - or put the functions in a submodule and `include`/`extend` that submodule

- id: ruby-modules-refinements-04
  answer: |
    Refinements let you add or override methods on an existing class only within a lexical scope, instead of reopening the class globally (monkey-patching). Monkey-patching changes behavior for every object everywhere, can conflict with other libraries, and leaks past the file. A refinement is contained: outside the scope, the patched class is untouched.

    Activation: define the refinement, then `using` it in the file/scope where it should apply.

    ```ruby
    module Shout
      refine String do
        def shout; upcase + "!"; end
      end
    end

    using Shout        # in this file/scope
    "hi".shout         # => "HI!"
    ```

    Gotchas: refinements do not apply to methods dispatched through `method_missing`, do not apply to code outside the `using` scope, are not inherited by subclasses (a known rough edge), and cannot globally change existing behavior for other objects.

- id: ruby-objects-methodmissing-01
  answer: |
    `method_missing(name, *args, &block)` is invoked when an object receives a message it does not respond to. You can dispatch dynamically inside it — delegate to another object, implement a DSL, or fake attributes. You must call `super` for messages you do not handle, or you lose the default NoMethodError.

    You should also define `respond_to_missing?(name, include_private = false)`, because `respond_to?` consults that method rather than `method_missing`. Without it, `obj.respond_to?(:foo)` returns false even though calling `foo` would work — breaking introspection, serializers, and libraries that probe objects.

    ```ruby
    def method_missing(name, *args, &blk)
      return super unless name.to_s.start_with?("find_by_")
      # ... handle dynamically
    end

    def respond_to_missing?(name, include_private = false)
      name.to_s.start_with?("find_by_") || super
    end
    ```

    Caveats: slower than real methods, and it silently swallows typos.

- id: ruby-objects-send-02
  answer: |
    `send(:name, *args)` calls the method named by the symbol/string on the receiver, bypassing visibility — it can invoke private and protected methods.

    `public_send(:name, *args)` only calls public methods and raises NoMethodError for private or protected ones.

    They differ only in that visibility check; both accept arguments and a block (`send(:m, 1, &blk)`). Typical uses: dynamic dispatch, calling generated APIs, and (carefully) testing private methods.

- id: ruby-objects-attr-03
  answer: |
    - `attr_reader :name` defines a getter `name` that returns `@name`.
    - `attr_writer :name` defines `name=` that stores into `@name`.
    - `attr_accessor :name` defines both.

    They are shorthand for methods generated at class-definition time.

    `define_method(:name) { ... }` (or `define_method(:name, proc)`) defines a method whose body is a block. It can close over local variables, compute values, and be created dynamically with a runtime-computed name (`define_method("get_#{kind}".to_sym)`), which `attr_*` cannot do. This is the workhorse of metaprogramming.

- id: ruby-objects-visibility-04
  answer: |
    `private` marks methods so they cannot be called with an explicit receiver — not even `self.foo`. They must be called without a receiver (implicit self).

    `protected` allows an explicit receiver, but only when the caller is another instance of the same class (or a subclass). It exists for logic that needs to inspect a peer object's state, such as `==`, `<=>`, or comparison operators.

    Both are visibility levels only; they do not affect inheritance or `respond_to?`. Used with no argument they apply to methods defined afterward; used with symbols they change existing methods. `private_class_method` and singleton-class variants exist for class/object methods.

- id: ruby-enumerable-include-01
  answer: |
    Implement `each`, yielding each element of the collection.

    With `each` you get the whole Enumerable mixin for free: `map`, `select`/`filter`, `reject`, `find`/`detect`, `reduce`/`inject`, `each_with_object`, `each_with_index`, `sort`/`sort_by` (via Comparable), `min`/`max`, `count`, `include?`, `each_slice`, `each_cons`, `group_by`, `flat_map`, `zip`, `take`/`drop`, `lazy`, and more.

    ```ruby
    class Playlist
      include Enumerable
      def each(&blk); @tracks.each(&blk); end
    end
    ```

    Note: `Comparable` is separate and requires `<=>`. For `.lazy` to behave well, `each` should pull on demand rather than materialize everything first.

- id: ruby-enumerable-reduce-02
  answer: |
    `reduce` (alias `inject`) folds a collection into a single value: `reduce(initial) { |memo, el| memo + el }`. The block's return value becomes the next memo. Without an initial argument, the first element seeds it (and an empty collection raises ArgumentError).

    `each_with_object(seed)` yields `(el, container)` and returns the container itself. It is a better fit when you are building or mutating an object (array, hash, string) and want to return that object directly — no memo reassignment, and the accumulator is named and visible.

    ```ruby
    [1,2,3].reduce(0) { |sum, n| sum + n }        # => 6
    [1,2,3].each_with_object({}) { |n, h| h[n] = n * 2 }  # => {1=>2, 2=>4, 3=>6}
    ```

    Rule of thumb: `reduce` when the result is a computed value; `each_with_object` when the result is a mutated collection.

- id: ruby-enumerable-lazy-03
  answer: |
    `.lazy` returns a Lazy enumerator that defers evaluation. Chained operations (`map`, `select`, `reject`, `flat_map`, ...) are composed into a pipeline that pulls elements one at a time from the source on demand, instead of building an intermediate array for each operation.

    This matters for large or infinite sequences because nothing is realized until it is needed, and short-circuiting methods (`take`, `first`, `detect`) stop pulling early:

    ```ruby
    (1..).lazy.map { |i| i * 2 }.first(5)   # => [2, 4, 6, 8, 10]
    ```

    Without lazy, `map` over an infinite enumerator never terminates and memory grows without bound.

- id: ruby-enumerable-comparable-04
  answer: |
    `include Comparable` and implement `<=>` (the spaceship operator), returning -1, 0, or 1 (or nil for incomparable values).

    You then get `<`, `<=`, `>`, `>=`, `==` (derived from `<=>`), `between?`, and `clamp`, and `sort`/`min`/`max` work through `<=>`.

    ```ruby
    class Version
      include Comparable
      attr :parts
      def <=>(other)
        parts <=> other.parts
      end
    end
    ```

    `clamp` relies on `<=>`. For classes that should not be Comparable, define the comparison operators directly. `<=>` should be a consistent total order for sorting to behave predictably; returning nil makes comparisons raise ArgumentError.

- id: ruby-metaprogramming-singleton-01
  answer: |
    Every object has a hidden singleton class (eigenclass) that holds its unique methods and sits above its class in the lookup chain; it is created lazily when needed.

    `class << self` inside a class body opens that class's singleton class, so methods defined inside are class methods — equivalent to `def self.foo`. `attr_accessor` and `define_method` inside it also affect the class object itself, giving class-level state and dynamically generated class methods.

    ```ruby
    class Foo
      class << self
        def bar; "bar"; end
        attr_accessor :registry
      end
    end
    Foo.bar        # => "bar"
    ```

    Inside an instance method, `class << self` (or `singleton_class`) opens that instance's eigenclass. Related: `define_singleton_method`, `obj.methods(false)`.

- id: ruby-metaprogramming-ivar-02
  answer: |
    `instance_variable_get(:@name)` reads the value of an instance variable by name (symbol or string); `instance_variable_set(:@name, value)` sets it. Companions: `instance_variables`, `instance_variable_defined?`, `remove_instance_variable`.

    They are appropriate for genuinely reflective or generic code — serializers, ORMs, delegation, debugging, metaprogramming helpers — where the variable name is only known at runtime.

    They bypass encapsulation, are slower than direct access, and defeat tooling that inspects a class's interface. Prefer `attr_reader`/`define_method` or a public API whenever the access pattern is known.

- id: ruby-metaprogramming-definemethod-vs-mm-03
  answer: |
    `define_method` creates a real method at runtime: fast dispatch, it appears in `methods`/`instance_methods`, `respond_to?` works naturally, and it can be inspected. Use it when the method names are known at definition time (including names built in a loop).

    `method_missing` intercepts unknown messages: flexible for truly dynamic or unenumerable names (DSLs, delegation, fake columns/attributes), but slower, it must be paired with `respond_to_missing?`, and it silently swallows typos.

    Rule of thumb: prefer `define_method` for anything enumerable up front; reserve `method_missing` for names that cannot be known in advance, and always `super` for messages you do not handle.

- id: ruby-metaprogramming-classnew-04
  answer: |
    `Class.new` (optionally `Class.new(SuperClass) { ... }`) creates a new anonymous class; the block is `class_eval`'d in the new class's context.

    Assigning it to a constant (`Foo = Class.new`) names it, which matters because:
    - anonymous classes are garbage-collected when nothing references them,
    - they print as `#<Class:0x...>`, which is poor for error messages and inspection,
    - they cannot be referenced by name later (constant lookup, `const_get`, deserialization, documentation).

    Use constants for anything you want to reference; keep anonymous classes for throwaway or inline subclassing. `Struct.new` and `Data.define` return classes the same way.

- id: ruby-error-standarderror-01
  answer: |
    A bare `rescue` (or `rescue => e`) catches `StandardError` and its subclasses — the "recoverable" application errors.

    `Exception` also includes `SystemExit`, `Interrupt` (Ctrl-C), `NoMemoryError`, `SignalException`, `NotImplementedError`, `LoadError`, and similar. Rescuing `Exception` (or `rescue Exception`) swallows process-control and fatal signals: the program cannot be interrupted cleanly, exit codes are lost, and genuinely unrecoverable states are hidden — making shutdown and debugging much harder.

    Best practice: rescue specific classes, or `StandardError`, and let Exception-level conditions propagate.

- id: ruby-error-ensure-retry-02
  answer: |
    `ensure` runs when the begin block finishes for *any* reason — normal completion, an exception (before it propagates), or a `return`/`break`/`throw` out of the body — after any matching `rescue`/`else`. It is for cleanup: closing files, releasing locks, restoring state. An exception raised inside `ensure` replaces the original unless handled.

    `retry`, inside a `rescue` clause, restarts the whole begin block from the beginning, re-executing the code that raised. It suits transient failures (network blips, lock contention) but must be bounded with a counter or timeout, or it can loop forever. It is not valid outside a rescue context.

- id: ruby-error-custom-03
  answer: |
    Define a class subclassing `StandardError` (or `Exception` if truly needed), optionally overriding `initialize` or adding helpers:

    ```ruby
    class PaymentError < StandardError
      def initialize(msg = "payment failed", code: nil)
        super(msg)
        @code = code
      end
      attr_reader :code
    end
    ```

    `raise` forms:
    - `raise PaymentError` — no message
    - `raise PaymentError, "msg"` — with message
    - `raise PaymentError.new("msg")` — explicit instance
    - `raise "string"` — raises RuntimeError with that message
    - bare `raise` — re-raises the current `$!`
    - `raise Klass, "msg", backtrace` — custom backtrace

    Exceptions carry `message`, `backtrace`, `cause` (automatic chaining when raised inside a rescue), and `full_message`.

- id: ruby-error-elserescue-04
  answer: |
    A method body is an implicit `begin`/`end`, so you can write `rescue` directly in the method (or in a `do`/`end` block) without an explicit `begin`:

    ```ruby
    def read
      File.read(path)
    rescue Errno::ENOENT
      nil
    end
    ```

    The optional `else` clause runs only if the body completed without raising — and crucially, exceptions raised inside `else` are NOT caught by the preceding `rescue` clauses; they propagate. That is the main reason to use it: success-path code that should not be swallowed by your error handling.

    Clause order is `begin` → `rescue` → `else` → `ensure`.

- id: ruby-strings-symbols-01
  answer: |
    A Symbol is an immutable, interned identifier-like object: each distinct name maps to exactly one object, so `:foo.equal?(:foo)` is true and comparison is effectively identity (pointer) comparison — fast and cheap to hash. A String is a mutable object compared by content (`==`), and two equal strings are different objects.

    Use symbols for method names, hash keys, flags/enums, and anything used as an identifier where identity and speed matter. Use strings for user-facing text or data that may be interpolated or modified.

    Caution: creating symbols from unbounded or untrusted input (`params[:x].to_sym`) historically leaked memory because symbols were not garbage collected. Modern Ruby added symbol GC, but it is still worth avoiding for arbitrary input. (I am not fully certain which Ruby version introduced symbol GC.)

- id: ruby-strings-frozen-02
  answer: |
    `# frozen_string_literal: true` as the first non-blank, non-shebang line of a file makes all string literals in that file frozen/immutable. Mutating them (`<<`, `sub!`, `upcase!`) raises FrozenError. Benefits: literals can be shared/interned by the compiler, allocation drops, and freezing becomes explicit.

    Subtlety: interpolated strings (`"hello #{name}"`) are NOT frozen even with the magic comment, because they are constructed at runtime — only literal strings are frozen. Also, `String.new("x")`, `dup`, `+`, and `+"x"` all produce unfrozen copies. Check with `#frozen?`.

- id: ruby-strings-quotes-03
  answer: |
    Double-quoted strings support interpolation (`"a#{b.c}d"`) and escape sequences (`\n`, `\t`, `\\`, `\e`, `\#{}`, `\uXXXX`). Single-quoted strings recognize only `\'` and `\\`; everything else is literal, so `'\n'` is a backslash followed by `n`.

    Interpolation evaluates the expression inside `#{}` (calling `to_s` on the result) and splices it in at runtime, producing a new mutable String.

    Single quotes are marginally faster to parse and are the right default when no interpolation or escapes are needed.

- id: ruby-strings-percent-04
  answer: |
    `%w[a b c]` is an array-of-strings literal: whitespace-separated words, no inner quotes required, and the delimiters can be brackets, parens, braces, or any paired character (nesting must balance).

    `%i[a b c]` is the same but produces symbols.

    Neither supports interpolation. Use `%W[...]` for interpolated strings; `%I[...]` is the non-interpolating symbol variant (different escaping rules for `#{`). Escaping differs slightly from quoted strings — a backslash escapes the delimiter.

- id: ruby-collections-hashdefault-01
  answer: |
    `Hash.new(0)` sets a default *value*: missing keys return that same object `0`, and reading does not insert anything. `h[:a] += 1` works (it assigns), but `h[:a] << 1` fails because `0` has no `<<`.

    `Hash.new { |h, k| h[k] = [] }` sets a default *proc*: when a missing key is read, the block runs with the hash and key, and here it stores a fresh array per key and returns it — so `h[:a] << 1` works and accumulates.

    The difference matters because the block form mutates the hash on access (the key then exists), gives per-key initialization, and can return or compute any object. The value form shares one default and only suits scalars you always assign. Both differ from `Hash.new` (nil default). Use `fetch` or `key?` to avoid triggering defaults.

- id: ruby-collections-kwargs-02
  answer: |
    Ruby 3.0 made keyword arguments a distinct thing from a trailing positional Hash. Changes:
    - A method with keyword parameters (`def m(a:, b: 1)` or `def m(**opts)`) no longer accepts a bare hash as keywords — you must splat: `m(**hash)`.
    - A method with only positional parameters no longer receives keywords as a hash; it raises ArgumentError instead of silently converting.
    - A method declared `**opts` receives an empty hash when no keywords are passed.

    To pass a hash's contents as keywords, splat it: `m(**hash)`. To merge hashes into keywords: `m(**h1, **h2)` (later keys win).

    For transitional compatibility with code that forwards arguments, `Module#ruby2_keywords` / `Hash.ruby2_keywords?` exist as a stopgap, not a permanent fix. Blocks and lambdas also distinguish keyword arguments from a trailing hash accordingly.

- id: ruby-collections-splat-03
  answer: |
    In a definition:
    - `*args` collects all remaining positional arguments into an Array (`def m(*args)`).
    - `**opts` collects keyword arguments into a Hash.
    - `&blk` captures the block.
    - `*` also destructures in assignments: `a, *rest = [1, 2, 3]`.

    In a call:
    - `m(*array)` expands an array (or anything responding to `to_a`) into positional arguments.
    - `m(**hash)` expands a hash into keyword arguments. In Ruby 3.0+, an empty hash splat passes no keywords at all, and `**nil` is allowed and passes nothing.
    - They can be mixed: `m(1, *ary, key: 2, **opts)`.

    In calls, `*` requires the object to respond to `to_a` and `**` to respond to `to_hash`.

- id: ruby-collections-safenav-data-04
  answer: |
    `&.` (safe navigation) short-circuits: `a&.b` returns nil if `a` is nil instead of raising NoMethodError, and the chain stops — `a&.b&.c` propagates nil through the `&.` links, while a non-nil receiver continues normally. It only guards against nil, not other exceptions.

    `Data.define(:name, :age)` (Ruby 3.2) creates an immutable value class: instances are frozen, initialized by keyword (or positional) arguments, expose readers, and support:
    - `#with(**changes)` for non-mutating updates,
    - value equality (`==`, `eql?`, `hash`),
    - `#members`, `#to_h`, `#inspect`,
    - pattern matching via `#deconstruct` (positional) and `#deconstruct_keys` (keyword).

    Unlike Struct, there are no mutators (`[]=` is absent), which makes Data suitable for immutable records and value objects.
```
