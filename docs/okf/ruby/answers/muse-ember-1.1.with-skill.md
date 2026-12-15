- id: ruby-blocks-procvslambda-01
  answer: |
    Two main differences: (1) Arity strictness: a lambda checks arguments strictly and raises ArgumentError on wrong number, like a method; a Proc is lenient, padding missing arguments with nil and ignoring extra arguments. (2) Return semantics: `return` inside a lambda returns from the lambda only, while `return` inside a non-lambda Proc returns from the enclosing method (which can cause LocalJumpError if that method has already exited). A lambda also reports `proc.lambda? #=> true`.
- id: ruby-blocks-yield-02
  answer: |
    `yield` executes the block passed to the current method. It may pass arguments to the block, and its value is the block's return value. Calling `yield` when no block was given raises `LocalJumpError`. `block_given?` returns whether the current method was called with a block, so code can make the block optional:
    def maybe
      yield if block_given?
    end
- id: ruby-blocks-ampblock-03
  answer: |
    In a definition, `def m(&block)` captures the block passed to the call as a Proc object bound to `block` (or nil if no block was passed), so the method can call it with `block.call(...)` or `yield` is not needed; `&` converts a block/proc/lambda to a Proc via `to_proc`. In a call, `arr.map(&:to_s)` is shorthand for passing a block that calls that method on its argument: `&:to_s` is converted to a Proc (Symbol#to_proc) roughly `proc { |x| x.to_s }`. More generally `&obj` in argument position converts obj with `to_proc` into a block.
- id: ruby-blocks-create-04
  answer: |
    Create a lambda with `lambda { |x| ... }` or the arrow form `->(x) { ... }`; the arrow form is a lambda with strict argument checking. A plain Proc is created with `Proc.new { |x| ... }` (more permissive arity, and `return` inside returns from the enclosing method). Invoke any Proc/lambda with `.call(args)`, its alias `.[]`, `===`, or by yielding: `my_lambda.call(1)`, `my_lambda[1]`, `my_lambda === 1` returns the block's result for `.call`/`[]`.
- id: ruby-modules-includeextendprepend-01
  answer: |
    `include M` inside class C inserts M into C's ancestor chain just after C (`C.ancestors #=> [C, M, ...]`), so M's instance methods become instance methods of C and of its subclasses, and C's own methods override M's. `extend M` inserts M into the singleton-class ancestor chain of the receiver object itself (for a class, `class << self`), so M's methods become methods on that specific object/class only — when used in a class body they act as class methods, not instance methods, and instances do not get them. `prepend M` inserts M before C in the ancestor chain (`[M, C, ...]`), so M's methods run first and can override C's own methods, calling `super` to reach C's implementation.
- id: ruby-modules-ancestors-super-02
  answer: |
    `super` calls the next implementation of the same method found after the defining class/module in the receiver's ancestor chain (the linearised lookup order reported by `ancestors`). Bare `super` forwards the original arguments and block; `super()` passes none; `super(args)` passes explicit ones. Included modules are inserted into the ancestor chain between the including class and its superclass, so their methods override the superclass's and are overridden by the class's own methods; later inclusions sit closer to the class. That is how `super` from a class reaches an included module, and from there the superclass.
- id: ruby-modules-namespace-03
  answer: |
    Besides mixins, a module's primary use is namespacing: grouping related classes, constants, and methods under one name to avoid collisions (e.g. `module Geometry; class Point; end; end`). A callable module function is defined with `def self.foo(...); end`, which defines a singleton method on the module callable as `Geometry.foo`, or by marking instance methods with `module_function`, which makes them private instance methods and public singleton copies callable as `Mod.foo` without including the module.
- id: ruby-modules-refinements-04
  answer: |
    Reopening a class globally changes it for the whole process, affecting all callers and risking conflicts with other libraries. A refinement is a lexically scoped, opt-in monkey-patch: `module R; refine(String) { def shout; upcase + "!"; end }; end`, activated only where `using R` appears (file, class/module body, or block), after which the refined methods apply only in that scope. Code that does not `using` the refinement sees the original class.
- id: ruby-objects-methodmissing-01
  answer: |
    `method_missing(name, *args, &block)` is invoked when a message is sent to a receiver that does not respond to that method (no matching method in its ancestor/singleton chain), giving a hook for dynamic delegation/generation. Always handle only the names you own and call `super` for every other name, so genuine typos still raise NoMethodError instead of silently returning nil. You must also override `respond_to_missing?` with the same name predicate (falling through to `super`) so that introspection — `respond_to?`, duck-typing checks, and libraries relying on it — correctly reports true for the dynamically handled methods; otherwise code that checks `respond_to?` before calling will wrongly refuse. Example shape: return super unless name matches your pattern; define `respond_to_missing?` to return true for that same pattern or `super`.
- id: ruby-objects-send-02
  answer: |
    `send` and `public_send` both invoke a method by name given as a Symbol or String, with given arguments and optional block, enabling dynamic dispatch. They differ only on visibility: `send` may call private and protected methods, while `public_send` raises `NoMethodError` for any non-public method. Prefer `public_send` unless deliberately bypassing encapsulation is intended.
- id: ruby-objects-attr-03
  answer: |
    `attr_reader :x` generates a getter method `x` returning `@x`. `attr_writer :x` generates a setter `x=(v)` assigning `@x`. `attr_accessor :x` generates both. Multiple names can be passed. `define_method(name) { ... }` defines an instance method dynamically at runtime from a block/proc, where `name` can be a computed symbol/string; it is used in metaprogramming and loops to create many methods, capture variables from the enclosing scope as closures, and define methods whose names are not known literally in source.
- id: ruby-objects-visibility-04
  answer: |
    Both restrict calls from outside the object, but they differ in explicit receivers. A `private` method normally cannot be called with any explicit receiver (the `self.` form added in Ruby 2.7 and attribute writers are exceptions); it is meant to be called with no receiver on `self`. A `protected` method may be called with an explicit receiver only when that receiver is `self` or another instance of the same class (or subclass), so sibling instances can access each other's protected methods.
- id: ruby-enumerable-include-01
  answer: |
    You must implement `each`, yielding each element one at a time (and returning an Enumerator when called without a block). Including `Enumerable` then provides the whole API implemented in terms of `each` for free: `map/collect`, `select/find_all`, `reject`, `detect/find`, `inject/reduce`, `count`, `min/max`, `sort`, `group_by`, `to_a`, `any?/none?/all?`, `zip`, `take`, `drop`, etc. — on your custom collection class without reimplementing them.
- id: ruby-enumerable-reduce-02
  answer: |
    `reduce` (alias `inject`) folds an enumerable into a single value: each element is combined with an accumulator, either via a block `|acc, x|` or a Symbol like `:+`. Without an initial value the first element seeds the accumulator, and an empty enumerable yields `nil`. `each_with_object(memo)` is a better fit when building a mutable collection (Hash, Array, Set) by mutating a fixed memo object rather than threading an immutable accumulator through reassignment; it always returns the memo and reads as accumulation-into-a-container rather than arithmetic folding.
- id: ruby-enumerable-lazy-03
  answer: |
    `.lazy` wraps the enumerable in a lazy enumerator that defers evaluation: intermediate operations like `map/select` build a pipeline and do no work (and realize no intermediate arrays) until a terminal operation (`first`, `take(n)`, `to_a`, `force`, `each`) demands elements, and then elements are pulled through the pipeline one at a time only as needed. This matters for large sequences (avoids materializing huge intermediates/chaining) and for infinite sequences (e.g. `(1..).lazy.select {...}.first(3)`), where eager evaluation would never terminate but lazy short-circuits at the requested count.
- id: ruby-enumerable-comparable-04
  answer: |
    Include the `Comparable` module and define `<=>` (the spaceship operator) to return -1, 0, or 1 by comparing the sort key of `self` with the other's, or `nil` for incomparable objects:
    class Version
      include Comparable
      def <=>(o); key <=> o.key; end
    end
    `Comparable` then supplies `<`, `<=`, `>`, `>=`, `==`, `between?`, and `clamp`, and `sort`/`min`/`max` work via `<=>`.
- id: ruby-metaprogramming-singleton-01
  answer: |
    Every object has a unique, unnamed singleton class (eigenclass) associated only with that object, sitting at the head of its singleton ancestor chain and inheriting from the object's class hierarchy as applicable (`Class` for classes); singleton methods defined on an object live there, which is why they work only on that one object. `class << self` inside a class body opens the singleton class of `self` (the class itself), so methods defined inside that block become singleton methods of the class — i.e. class methods, callable on the class but not on its instances — and you can also there use `attr_accessor`, `private`, etc. scoped to those class methods.
- id: ruby-metaprogramming-ivar-02
  answer: |
    `instance_variable_get(:@x)` reads the instance variable named `@x` (Symbol or String) without an accessor method, and `instance_variable_set(:@x, v)` writes it, returning `v`. They are appropriate in metaprogramming: defining or using accessors dynamically, generic serialization/cloning, or accessing state when no reader/writer exists. The trade-off is bypassed encapsulation and no typo protection for `set` (it silently creates a new variable); an invalid variable name raises `NameError`.
- id: ruby-metaprogramming-definemethod-vs-mm-03
  answer: |
    `define_method` creates real, discoverable methods up front: they appear in `respond_to?`/`methods`, have normal dispatch performance, stack traces, and arity from the block; it suits a known, enumerable set of names. `method_missing` handles names lazily/at call time, suiting unbounded or pattern-generated names (e.g. any `get_*`, dynamic finders) without defining thousands of methods, but the cost is invisibility unless you also implement `respond_to_missing?` (with `super` fallthrough), slower dispatch, poorer discoverability/debugging, and risk of swallowing typos if you forget `super`. Trade-off: upfront discoverability/performance vs. lazy generality for open-ended name spaces.
- id: ruby-metaprogramming-classnew-04
  answer: |
    `Class.new` creates a new anonymous class, subclassing `Object` by default or a given superclass; an optional block is `class_eval`'d in the new class to define methods and constants:
    klass = Class.new(parent) { def greet; "hi"; end }
    Assigning it to a constant names it (`klass.name` becomes that constant path, nicer `inspect`/error messages) and makes it reopenable as a proper named class; before assignment its name is `nil` and it inspects as `#<Class:0x...>`.
- id: ruby-error-standarderror-01
  answer: |
    A bare `rescue`/`rescue => e` rescues only StandardError and its subclasses (ordinary recoverable runtime errors like ArgumentError, NoMethodError, IOError). Rescuing `Exception` also catches fatal, non-recoverable conditions — SystemExit, Interrupt (Ctrl-C/SignalException), NoMemoryError, SystemStackError, SecurityError in some cases at the Exception root — which you should not suppress: catching them prevents clean shutdown, swallows interrupts, hides unrecoverable state, and can leave the process in a corrupt/memory-exhausted state by trying to continue. Rescue StandardError (or specific subclasses) and let Exception-level failures propagate to the top.
- id: ruby-error-ensure-retry-02
  answer: |
    `ensure` runs unconditionally when the `begin` block exits: on normal completion, after a `rescue` has handled an exception, before an unhandled exception propagates, and on `return`/`break`/`next` out of the block ( barring process exit or kill). `retry` inside a `rescue` handler restarts execution from the top of the `begin` block, re-running the protected code; guard it with a counter/state to avoid infinite loops.
- id: ruby-error-custom-03
  answer: |
    Define `class MyError < StandardError; end` (subclassing StandardError so a bare rescue catches it; add state/initializers as needed). Forms of `raise`: `raise MyError` (raises with default message); `raise MyError, "message"`; `raise MyError.new("message")` (optionally `cause:`); `raise "message"` (raises RuntimeError with that message); `raise exception_instance` (any object responding to `exception`); and bare `raise` inside a rescue re-raises the current exception. `raise SomeClass, msg, backtrace_array` also sets an explicit backtrace.
- id: ruby-error-elserescue-04
  answer: |
    The optional `else` clause of a `begin`/`rescue` runs only when the protected block completes with no exception (and no `return` out of it), after the body and before `ensure`. It marks the clean success path separately from the normal flow inside `begin` and from `rescue`, avoiding a success flag variable and keeping "what to do if nothing went wrong" distinct from code that must run regardless (`ensure`) or only on failure (`rescue`).
- id: ruby-strings-symbols-01
  answer: |
    A String is a mutable sequence of characters: two strings with equal content are distinct objects (`"a".equal?("a") #=> false` for literals, different `object_id`), can be mutated in place (`<<`, `gsub!`), and cost a new allocation per creation. A Symbol is an immutable, interned name identifier: all symbols with the same content are the identical object (`:a.equal?(:a) #=> true`, same `object_id`), historically not garbage-collected per creation, and compared by identity internally. Hence symbols suit identifiers — method names, hash keys for fixed vocabularies, states — while strings suit mutable/dynamic text content, user input, file paths, and messages.
- id: ruby-strings-frozen-02
  answer: |
    The `# frozen_string_literal: true` magic comment (first lines of the file, before code) makes every string literal in that file frozen; mutating one with `<<`, `concat`, `upcase!`, etc. raises `FrozenError`, catching accidental mutation and enabling deduplication. Subtlety: interpolated string literals are still created unfrozen and mutable, since their content is computed dynamically, as are strings built with `String.new`.
- id: ruby-strings-quotes-03
  answer: |
    Double-quoted literals `"..."` support escape sequences (`\n`, `\t`, `\"`) and interpolation; single-quoted literals `'...'` are almost literal, recognizing only `\\` and `\'`, with no interpolation or other escapes (so `'a\nb'` is four characters backslash-n included, `'"#{x}"'` stays literal). String interpolation is `#{expr}` inside a double-quoted (or `%(...)`) string: the expression is evaluated and its `to_s` result is spliced in, e.g. `"Hello, #{name}!"`. `%q{...}` behaves like single quotes and `%{...}`/`%(...).` like double quotes.
- id: ruby-strings-percent-04
  answer: |
    `%w[...]` produces an Array of Strings by splitting the contents on whitespace: `%w[red green blue]` gives `["red", "green", "blue"]` (no commas; the delimiter brackets can be `()`, `{}`, `||`, etc.). `%i[...]` is the same but produces Symbols: `%i[red green]` gives `[:red, :green]`. The capitalised forms `%W[...]`/`%I[...]` additionally interpolate `#{...}` and escapes.
- id: ruby-collections-hashdefault-01
  answer: |
    `Hash.new(0)` sets a default value object returned for missing keys without storing it; each lookup returns the same object `0`, which works for immutable defaults (e.g. counting with `h[k] += 1`). `Hash.new { |h, k| h[k] = [] }` runs a block with the hash and key on each missing-key access, so it can compute and store a distinct default per key — enabling auto-vivification like `h[k] << x`. The difference matters because `Hash.new([])` (a single array as default) returns the same array object for every missing key, so mutating it pollutes all keys, whereas the block form creates a fresh `[]` per key and stores it.
- id: ruby-collections-kwargs-02
  answer: |
    In Ruby 3.0 keyword arguments were fully separated from positional Hashes: a method defined with keywords (`def foo(k: 1)`) no longer auto-converts a trailing positional Hash, and a brace Hash argument `foo({k: 1})` is passed positionally, not as keywords. To pass an existing Hash as keywords, double-splat it: `foo(**hash)` (with `**nil` forwarding no keywords). Likewise `**kwargs` captures keywords separately from a positional `hash` parameter.
- id: ruby-collections-splat-03
  answer: |
    Splat `*`: in a definition, `def m(*args)` collects all remaining positional arguments into an Array `args` (also `def m(a, *rest, z)`); in a call, `m(*array)` unpacks an array into separate positional arguments; `*array` in an array literal/`[1, *rest, 2]` splices elements. Double-splat `**`: in a definition, `def m(**kwargs)` collects keyword arguments into a Hash; in a call, `m(**hash)` converts a hash into keyword arguments; `**hash` in a hash literal merges it. `**nil` in a definition rejects keywords, and bare `**` forwards collected keywords in Ruby 3+ forwarding.
- id: ruby-collections-safenav-data-04
  answer: |
    The safe-navigation operator `&.`, e.g. `a&.b&.c`, calls the method only if the receiver is non-`nil`; if any receiver is `nil` the whole chain short-circuits to `nil` instead of raising `NoMethodError`. `Data.define(:name, :age)` (Ruby 3.2) creates an immutable value-object class: instances are built with keyword arguments, expose readers (no writers), compare/hash by value, support pattern matching via `deconstruct`, and `with(**changes)` returns a modified copy; instances are frozen, unlike a mutable `Struct`.
