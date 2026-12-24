- id: ruby-blocks-procvslambda-01
  answer: |-
    Two main differences:
    1. Arity: a lambda checks argument count strictly, like a method (wrong count raises ArgumentError). A non-lambda Proc is lenient: missing arguments become nil, extra arguments are ignored, and array destructuring differs for a single Array argument. `lambda?` distinguishes them.
    2. `return`: inside a lambda, `return` exits only the lambda and returns to its caller. Inside a Proc, `return` tries to exit the enclosing method in which the Proc was created (raising LocalJumpError if that method has already returned).
- id: ruby-blocks-yield-02
  answer: |-
    `yield` invokes the anonymous block passed to the current method, with arguments becoming the block parameters, without needing a named Proc. It raises LocalJumpError if no block was given. `block_given?` checks whether a block was supplied, so the method can guard `yield` or supply default behavior instead of crashing.
- id: ruby-blocks-ampblock-03
  answer: |-
    In `def m(&block)`, `&` captures the caller's block into a Proc object bound to `block`, which can be called with `block.call`, inspected, or forwarded to another method as `&block`. In `arr.map(&:to_s)`, `&` turns the object into a block by calling `to_proc` on it; `Symbol#to_proc` yields `{ |x| x.to_s }`, so each element is converted with `to_s`. It also works with a Proc: `arr.map(&my_proc)`.
- id: ruby-blocks-create-04
  answer: |-
    Create a lambda with `->(x) { x + 1 }` or `lambda { |x| x + 1 }`. Create a non-lambda Proc with `proc { |x| x + 1 }` or `Proc.new { |x| x + 1 }`. Blocks can also be captured as a Proc with `def m(&blk)` or passed implicitly and invoked with `yield`.
    Invoke a Proc/lambda with `.call(args)`, `[args]` (e.g. `f.(1)` or `f[1]`), or `===` (useful in `case/when`). Pass a Proc as a block with `&proc`; invoke an implicit block with `yield`.
- id: ruby-modules-includeextendprepend-01
  answer: |-
    `include M`: inserts M after the class itself in the instance-method lookup chain, before the superclass. Class methods override M, and M overrides the superclass.
    `extend M`: adds M's instance methods as singleton methods of the receiver. For a class, they become class methods; M appears in the singleton class's ancestors.
    `prepend M`: inserts M before the class in the ancestor chain, so M's methods take precedence over the class's own methods and can call the class's version via `super`.
    Ancestor order: prepended modules, class, included modules (most recently included first), superclass, Object, Kernel, BasicObject; `extend` affects `obj.singleton_class.ancestors`.
- id: ruby-modules-ancestors-super-02
  answer: |-
    `super` calls the next method of the same name along the ancestor chain, starting immediately after the method's defining owner. Plain `super` forwards the current arguments; `super()` forwards none; `super(args)` forwards explicit ones. Inside an included module, `super` continues to earlier included modules or the superclass.
    Method lookup checks the object's singleton class (and its prepended/included modules), then the class's prepended modules, the class itself, its included modules in reverse inclusion order, then the superclass up through Object/Kernel/BasicObject. Included modules therefore sit between the class and its superclass: the class wins over the module, and the module wins over the superclass.
- id: ruby-modules-namespace-03
  answer: |-
    Modules also serve as namespaces: grouping constants, classes, and methods under a name (e.g. `module Api; class Client; end; end` -> `Api::Client`) to avoid top-level collisions.
    Callable module functions are defined as singleton methods with `def self.helper`, or by using `extend self`, or with `module_function :helper` (which makes the instance method private and copies it as a module singleton method). Callers use `MyModule.helper`.
- id: ruby-modules-refinements-04
  answer: |-
    Reopening a class ("monkey-patching") changes that class globally for the whole program, risking collisions with other libraries. Refinements scope such extensions: `module MyRef; refine String do; def shout; upcase + "!"; end; end; end` only affects String inside scopes that explicitly activate it.
    Activation is lexical, via `using MyRef` at top level of a file or inside a class/module body (not inside a method). The refinement is active from that point to the end of the lexical scope and takes precedence over regular methods there.
- id: ruby-objects-methodmissing-01
  answer: |-
    When normal method lookup fails, Ruby calls `method_missing(name, *args, &block)`, letting the object handle dynamic or delegated methods. Unhandled names should call `super` so the standard NoMethodError is raised normally.
    `respond_to_missing?(name, include_private = false)` must also be overridden to return true for those dynamic names, because `respond_to?`, `method`/`public_method`, `&`-to-Proc conversion, and introspection consult it when lookup fails. Without it, `obj.respond_to?(:dyn)` returns false even though `obj.dyn` works.
- id: ruby-objects-send-02
  answer: |-
    `obj.send(:name, *args)` invokes a method by name at runtime, bypassing visibility so private and protected methods can be called. `obj.public_send(:name, *args)` honors visibility and raises NoMethodError for private/protected methods.
    They differ exactly on visibility enforcement; prefer `public_send` when the method name comes from external input. `__send__` exists as a bypass-proof version of `send` in case a class overrides `send`.
- id: ruby-objects-attr-03
  answer: |-
    `attr_reader :x` defines a getter `x` returning `@x`; `attr_writer :x` defines `x=(v)` assigning `@x`; `attr_accessor :x` defines both. They generate simple instance methods (no validation or lazy logic).
    `define_method(:name) { |args| ... }` defines a real method dynamically on a class/module at runtime from a block. The block is a closure over surrounding local variables, avoids string `eval`, allows dynamic method names, and the resulting method behaves like any defined method (`respond_to?`, `arity`, `super`, visibility modifiers).
- id: ruby-objects-visibility-04
  answer: |-
    Both are less visible than public methods, but with different call rules. `private` methods can only be called with an implicit receiver from within the class (and its instances/subclasses); `obj.private_method` is forbidden, with the narrow modern exception of `self.setter = value`.
    `protected` methods may be called with an explicit receiver when that receiver is an instance of the same class or a subclass relative to the caller, e.g. `other.age` inside an instance method of the same class (common for comparing internal state). Both apply to instance methods; use `private_class_method` or `private` inside `class << self` for class methods.
- id: ruby-enumerable-include-01
  answer: |-
    Implement `each` to yield successive elements one by one and `include Enumerable`. That single method is the entire contract.
    In return you get the whole Enumerable API built on `each`: `map`/`collect`, `select`/`find_all`, `reject`, `find`/`detect`, `reduce`/`inject`, `any?`, `all?`, `none?`, `count`, `sort`, `min`, `max`, `group_by`, `partition`, `take`, `drop`, `zip`, `each_with_index`, `each_with_object`, `to_a`, `lazy`, and more.
- id: ruby-enumerable-reduce-02
  answer: |-
    `reduce`/`inject` fold an enumerable into one value: `enum.reduce(initial) { |memo, elem| new_memo }`, or `enum.reduce(:+)` with a symbol/method name; without an initial value the first element is the memo. The block's return value becomes the next memo, and the final memo is returned.
    `each_with_object(obj)` passes the same accumulator object to each element and always returns that object. It is a better fit when mutating a collection (building a Hash or Array): you mutate the accumulator in place and never need to return it each iteration, avoiding accidental nil/wrong returns or repeated copying of immutable accumulators such as integers.
- id: ruby-enumerable-lazy-03
  answer: |-
    `.lazy` returns an `Enumerator::Lazy` wrapper so subsequent chain operations (map, select, flat_map, take_while, etc.) are deferred and fused: elements are pulled on demand only when a consuming method like `first`, `take`, `each`, or `to_a` runs, with no intermediate arrays allocated.
    This makes large or infinite sequences practical, e.g. `(1..).lazy.select(&:odd?).map { |n| n * n }.take(5).to_a`, because only as many elements as needed are computed instead of eagerly processing the entire source.
- id: ruby-enumerable-comparable-04
  answer: |-
    `include Comparable` and implement `<=>` returning a negative integer, 0, or a positive integer (or `nil` when the two objects cannot be compared).
    Comparable then supplies `<`, `<=`, `==`, `>`, `>=`, `between?`, and `clamp` in terms of `<=>`. Since `sort`, `min`, `max`, and `sort_by` use `<=>`, implementing it plus including Comparable also makes instances work with Enumerable sorting.
- id: ruby-metaprogramming-singleton-01
  answer: |-
    Every object has a singleton class (eigenclass): a hidden class specific to that one object, sitting between the object and its class in method lookup. Methods defined there override the object's class methods for that object only; for a Class object, its singleton class holds its class methods.
    `class << self` inside a class body opens that class's singleton class, so methods defined inside become class methods on it (equivalent to `def self.foo`). It is also used for class-level `attr_accessor`, `private` on class methods, and defining class-specific state.
- id: ruby-metaprogramming-ivar-02
  answer: |-
    `obj.instance_variable_get(:@name)` reads an instance variable by name (Symbol or String), returning nil if unset; `obj.instance_variable_set(:@name, value)` sets it and returns the value. Neither requires an accessor and both bypass visibility/encapsulation.
    Appropriate for metaprogramming, frameworks, serialization, dynamic attributes, debugging, or tests where variable names are computed at runtime. In ordinary application code, prefer `attr_reader`/`attr_writer`/`attr_accessor` or explicit methods; related helpers are `instance_variable_defined?` and `remove_instance_variable`.
- id: ruby-metaprogramming-definemethod-vs-mm-03
  answer: |-
    `define_method` creates actual methods in the class: they show up in `instance_methods`, `respond_to?` is accurate automatically, `method`, `arity`, `super`, and visibility work normally, and the block closes over lexical variables. It suits a known, finite set of method names, at the cost of one method entry per name.
    `method_missing` handles an open-ended, data-driven set of names with one hook and no up-front definitions, useful for delegation or proxies. The trade-offs are slower dispatch, no introspection/`respond_to?` support unless `respond_to_missing?` is implemented, and risk of masking typos as dynamic calls. Prefer `define_method` when names are known; use `method_missing` plus `respond_to_missing?` only for genuinely dynamic names.
- id: ruby-metaprogramming-classnew-04
  answer: |-
    `Class.new` creates a new anonymous Class object at runtime, optionally with a superclass and a body block: `Class.new(Parent) { def foo; :ok; end }`.
    Assigning it to a constant gives it a permanent name (`Widget = Class.new`), so `Widget.name` returns "Widget", constant lookup and error messages are meaningful, and it can be marshaled. Without a constant assignment the class is anonymous (`#<Class:0x...>`), can still be held in a local variable and instantiated, but has no constant path and cannot be dumped by Marshal.
- id: ruby-error-standarderror-01
  answer: |-
    `Exception` is the root of every raiseable condition, including serious VM/runtime ones that application code should not swallow: `SystemExit` (from `exit`), `SignalException` and `Interrupt` (Ctrl-C, SIGTERM), `NoMemoryError`, `SystemStackError`, `LoadError`, `SyntaxError`/`ScriptError`, `SecurityError`, `NotImplementedError`, and `fatal`.
    Rescuing `Exception` catches those and silently prevents termination or hides catastrophic failures, leaving the process running in a broken state and making it unkillable by normal signals. Bare `rescue` catches `StandardError`, which covers ordinary application errors; catch specific non-StandardError exceptions explicitly only when you truly intend to handle them.
- id: ruby-error-ensure-retry-02
  answer: |-
    `ensure` always runs when the begin block finishes, whether normally, after a rescued or unhandled exception, or on an early `return`, `break`, or `next`. It is for cleanup such as closing files or releasing locks; its value is discarded unless it contains an explicit `return`.
    `retry`, valid only inside a `rescue` clause, restarts the whole begin block from the top (with the original method arguments), allowing a failed operation to be attempted again, often with a bounded retry count.
- id: ruby-error-custom-03
  answer: |-
    Define a subclass of `StandardError` (or a more specific built-in): `class MyError < StandardError; attr_reader :detail; def initialize(msg, detail: nil); @detail = detail; super(msg); end; end`, then `raise MyError.new("bad input", detail: x)` or `raise MyError, "bad input"`.
    Forms of `raise` (`fail` is an alias): `raise "msg"` raises RuntimeError; `raise SomeException` instantiates it with its default message; `raise SomeException, "msg"`; `raise SomeException, "msg", backtrace` (3-arg form preserves a backtrace); bare `raise` inside a rescue re-raises the current `$!`; `raise e` re-raises a saved exception.
- id: ruby-error-elserescue-04
  answer: |-
    A method body acts as an implicit `begin`, so `rescue`/`else`/`ensure` can be written directly inside `def` without an explicit `begin`.
    The `else` clause runs only if the body completed without raising any exception, after the body and before `ensure`. Its value becomes the block's result. It lets you put success-path work outside the reach of the method's own `rescue` handlers, so errors from that work propagate instead of being caught, while `ensure` still runs in all cases.
- id: ruby-strings-symbols-01
  answer: |-
    Symbols are immutable, interned identifiers with identity semantics: `:foo.equal?(:foo)` is true and the same name maps to one object per process (dynamic symbols are garbage-collected in modern Ruby). Strings are mutable character sequences compared by content: `"foo" == "foo"` is true, but each literal is a distinct object unless frozen, and can be changed in place with `<<`, `gsub!`, etc.
    Symbols are lightweight and used for hash keys, method names, attribute names, and enum-like labels; strings hold text and data that is built or modified. Convert with `to_sym`/`intern` and `to_s`/`to_proc`.
- id: ruby-strings-frozen-02
  answer: |-
    `# frozen_string_literal: true` placed as the first comment in a file (after any shebang) makes every non-interpolated string literal in that file frozen, so mutation raises FrozenError and identical literals can share one allocation.
    Subtlety: interpolated strings (`"value: #{x}"`) are constructed at runtime and are NOT frozen by the magic comment; nor are strings from `String.new` or `+`. Call `.freeze` explicitly if you need those frozen. The directive is lexical to the file and can be disabled with `# frozen_string_literal: false`.
- id: ruby-strings-quotes-03
  answer: |-
    Double-quoted strings interpret backslash escapes (`\n`, `\t`, `\"`) and support interpolation (`"hi #{name}"`). Single-quoted strings are almost fully literal: only `\\` and `\'` are escapes, so `'\n'` is a backslash plus `n`, and `'#{name}'` stays literal text.
    String interpolation is `#{expression}` inside a double-quoted string: Ruby evaluates the expression, converts the result with `to_s`, and inserts it into a newly built String.
- id: ruby-strings-percent-04
  answer: |-
    `%w[a b c]` produces an Array of whitespace-separated Strings: `["a", "b", "c"]` (backslash can escape spaces).
    `%i[a b c]` produces an Array of Symbols: `[:a, :b, :c]`.
    Paired delimiters are flexible (`%w(...)`, `%w{...}`, `%w|...|`). Uppercase `%W[...]` and `%I[...]` are the interpolating, escape-processing variants.
- id: ruby-collections-hashdefault-01
  answer: |-
    `Hash.new(0)` returns the same immutable default object `0` for any missing key without inserting the key: `h[:x]` yields 0 but `h` stays `{}`. It suits numeric accumulators (`h[k] += 1` assigns `h[k] = 0 + 1`). With a mutable default like `Hash.new([])`, every key would share the same Array and it would not be stored.
    `Hash.new { |h, k| h[k] = [] }` uses a default proc invoked per missing key with the hash and key; assigning inside the proc stores a fresh Array for that key, so `h[:a] << 1; h[:b] << 2` keeps the keys separate. The assignment inside the block is essential; merely returning `[]` would neither store nor keep distinct arrays.
- id: ruby-collections-kwargs-02
  answer: |-
    Ruby 3.0 separated positional Hashes from keyword arguments: a positional Hash is never auto-converted into keywords. `def m(a: 1); end; m({a: 2})` raises ArgumentError; you must splat it with `m(**hash)`. Methods collect keywords with `def m(**opts)`, accept arbitrary ones with `**opts`, forward with `**`, and can forbid them with `**nil`; `**{}` in a call passes no arguments.
    The separation is one-directional: keywords passed to a method with no keyword parameters are converted into a trailing positional Hash, which is accepted if a positional slot or `*args` can take it (`def m(h) = h; m(a: 2)` returns `{a: 2}`), otherwise it raises an ordinary arity ArgumentError (`def m; end; m(a: 1)`). This lets `def m(h = {}, k: 0)` distinguish a positional options Hash from keywords.
- id: ruby-collections-splat-03
  answer: |-
    In method definitions: `*args` collects extra positional arguments into an Array, `**opts` collects extra keyword arguments into a Hash; bare `*` or `**` accepts and discards them; `*rest` can appear mid-list (`a, *rest, z`).
    In calls: `*arr` expands an Array (or `to_a`-convertible object) into separate positional arguments, and `**hash` expands a Hash (or `to_hash`-convertible object) into keyword arguments; `&proc` passes a Proc as the block. They also work in literals (`[*a, 1]`, `{**defaults, **overrides}`) and compose like `m(1, *arr, key: v, **opts)`.
- id: ruby-collections-safenav-data-04
  answer: |-
    `&.` (safe navigation) calls a method only when the receiver is not `nil`; if the receiver is `nil`, the expression short-circuits to `nil` without raising NoMethodError, so `user&.address&.city` is safe. It does not suppress other exceptions or call missing methods on non-nil receivers.
    `Data.define` (Ruby 3.2) builds an immutable value-object class: `Point = Data.define(:x, :y)` gives keyword or positional construction, readers, value equality (`==`, `eql?`, `hash`), `to_h`, `with` for a modified copy, and `deconstruct`/`deconstruct_keys` for pattern matching; instances are frozen and a block can add methods. It is a lightweight alternative to Struct for immutable records.
