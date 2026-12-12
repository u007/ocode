# php knowledge benchmark — answers
# Model: openrouter/qwen/qwen4-35b-a3b   (provider-stripped id: qwen/qwen4-35b-a3b)
# CLOSED-BOOK via ocode run, tools denied, empty scratch cwd. corpus_rev 1.

```yaml
- id: php-types-01
  answer: |
    `declare(strict_types=1)` turns off the default "coercive" argument mode for the file it is
    declared in. It is a compile-time directive and must be the first statement in the file
    (only `<?php` and comments may precede it), otherwise PHP emits a fatal error.

    Default (coercive) mode: PHP silently converts an argument to the declared parameter type when
    that conversion is lossless or well-defined — e.g. passing the string `"42"` to an `int`
    parameter yields `42`, passing `1.5` to an `int` parameter truncates to `1`, `null` may be
    passed to a non-nullable type only if the type is nullable or `mixed`.

    Strict mode: no such coercion happens for the call site. Passing a value whose type is not
    acceptable produces a `TypeError`. Allowed conversions in strict mode are limited to widening
    only: `int` → `float` is still permitted, but `float` → `int`, `int` → `string`, and
    `string` → `int` are rejected. `bool` is never coerced, and `null` is rejected unless the
    parameter is explicitly nullable (`?T`) or `mixed`.

    Two important caveats: (1) strict mode is decided by the file in which the *call* is written,
    not the file that defines the function — so a strict-types caller can still break a coercive
    callee and vice versa; (2) it applies to userland function calls, and for internal functions
    the behaviour is governed by the same strictness rules.

- id: php-types-02
  answer: |
    `==` (loose) compares values after applying PHP's type-juggling rules; `===` (identical)
    compares both type and value and never converts.

    Juggling rules for `==`: numbers vs. numeric strings compare numerically; a non-numeric string
    vs. a number compares the number as a string; `bool` vs. anything converts the other side to
    bool; `null` loosely equals only `null`, `false`, `""`, `0`, `"0"`, `[]`, and `0.0`.

    Surprising results (modern PHP 8):
    - `true == "false"` is `true`, because the non-empty string `"false"` is truthy and gets
      cast to `true`. A literal-looking `false` still compares equal to `true`.
    - `null == false` and `null == 0` are both `true`, so `null` sneaks into numeric comparisons.
    - `[] == null` is `true` (empty array loosely equals null), which is why an empty array can
      pass a loose `== null` check.
    - `"1" == "01"` is `true` (both are numeric strings, compared numerically).
    - Arrays compare element-wise and key-wise: `["a" => 1] == [1 => "a"]` is `false`, but
      `["a" => 1] == ["a" => 1.0]` is `true`.

    Historic juggling that PHP 8 removed: `0 == "foo"` was `true` in PHP 7 and is `false` in PHP 8,
    and `1 == "1abc"` is now `false` (previously `true`). That change is the reason `==` is now
    slightly safer, but it is still a footgun relative to `===`.

- id: php-types-03
  answer: |
    Union types (PHP 8.0): `int|string` declares that a value may be one of several types. For
    parameters it widens acceptance; for return types it widens what may be returned. `false`
    cannot appear as a standalone member of a union (`int|false` is a parse error — `false` is not
    a type on its own), and unions cannot be used for property types.

    Intersection types (PHP 8.1): `Countable&ArrayAccess` declares that a value must satisfy every
    listed type simultaneously. Only class/interface types may be intersected. Used for parameters
    and return types, and (in 8.2+) for the `instanceof`-like constraints of generics-ish code.
    Intersection types also cannot be used for properties.

    Nullable types: `?T` is the shorthand for the union `T|null`. `?int` is exactly `int|null`.
    A nullable type accepts `null` in addition to `T`; for a parameter it means `null` is allowed
    even when the type is otherwise non-nullable. `?T` and `T|null` are interchangeable and
    produce identical behaviour; `??` and `?->` are the operators that consume them.

    Practical note: `mixed` already includes `null`, so `?mixed` is invalid/redundant. And a
    parameter with a default of `null` is *not* automatically nullable in strict mode — you must
    write `?T` or `T|null` explicitly.

- id: php-types-04
  answer: |
    `never` (PHP 8.1): a return type meaning the function never returns control to the caller — it
    always throws or calls `exit`/`die`. It cannot be combined with other types in a union, and
    using it on a function that does return normally is a fatal `TypeError`. Correct when a
    function is guaranteed to abort: `throw new RuntimeException(...)` wrappers, assertion
    helpers, `exit()`-based terminators.

    `void`: a return type meaning "no value is returned". The function may execute `return;`
    (bare) but the return value must not be used. `void` cannot be combined with `?` or in unions,
    and a `void` call cannot be used as an expression. Correct for commands/side-effect-only
    methods: setters that mutate state, loggers, `array_push`-style helpers.

    `mixed` (PHP 8.0): the "any type including null" type. As a parameter it accepts everything;
    as a return type it says "I return something, but I can't promise which type". `mixed` is the
    opposite of a union in that it subsumes everything, so `?mixed` and `mixed|null` are invalid.
    Correct for genuinely dynamic APIs (e.g. `json_decode`, generic containers) where no single
    type can be promised.

    Rule of thumb: `never` = control flow always leaves; `void` = control returns but no value;
    `mixed` = a value is returned but its type is unknown.

- id: php-types-05
  answer: |
    Typed class constants were added in PHP 8.3. Syntax places the type before the name:
    `class C { const string NAME = 'x'; const int PORT = 8080; }`. The declared type is checked
    when the constant is evaluated, so a mismatched value is a fatal `TypeError` rather than a
    silent wrong-typed value. `mixed` is allowed as a constant type.

    Overriding rule: a subclass that redeclares a constant must declare the *same* type as the
    parent. PHP does not implement covariance or contravariance for class constants, so a child
    cannot widen (`int` → `mixed`) or narrow (`mixed` → `int`) the declared type. I am fairly
    confident about the "same type, no variance" rule; it is the one detail in this answer I would
    verify against the PHP 8.3 changelog if it mattered.

    Typed constants also interact with inheritance checks: the child's constant value must still be
    a valid value for the declared type, and the constant remains a compile-time-evaluated value
    (it is not a property and cannot be reassigned at runtime).

- id: php-enums-01
  answer: |
    A pure enum (PHP 8.1) declares only named cases with no associated values:
    `enum Suit { case Hearts; case Spades; }`. Cases are objects; there is no scalar payload.

    A backed enum gives every case a scalar value (int or string):
    `enum Suit: string { case Hearts = 'H'; case Spades = 'S'; }`. The value is the single source
    of truth for hydration and serialization.

    You need a backed enum whenever the cases must be constructed from external scalar data —
    reading a DB column, parsing an HTTP parameter, decoding JSON, or mapping to a config file.
    `Suit::from('H')` / `Suit::tryFrom('H')` only exist on backed enums, because a pure enum has
    nothing to look a case up by. Use a pure enum when the identity is the whole point (e.g.
    `Status::Active` with no wire representation) and a backed enum when the enum must round-trip
    through a scalar representation.

- id: php-enums-02
  answer: |
    `Suit::cases()` is a static method available on every enum. It returns an array of all cases
    in declaration order. It is the only way to enumerate cases, since enums cannot be iterated
    with `new` or reflected over as instances.

    `Suit::from($value)` and `Suit::tryFrom($value)` exist only on backed enums. Both take the
    backing value and return the matching case, or fail:
    - `from()` throws a `ValueError` if no case has that value. Use it when the value is
      guaranteed valid and you want a hard failure.
    - `tryFrom()` returns `null` if no case matches. Use it when the value may be invalid and you
      want to handle it rather than crash.

    Neither method accepts a case object as input — you pass the scalar backing value, not the
    enum instance. Note also that `cases()` on a backed enum returns case objects, from which you
    read `->value` to get the scalar back.

- id: php-enums-03
  answer: |
    Yes to all three. An enum may declare methods, constants, and implement interfaces (and use
    traits). A common pattern is an interface that the enum implements, so the enum can be
    substituted for other implementations.

    Key restrictions versus a normal class:
    - It cannot be instantiated with `new`; cases are the only instances and they are singletons.
    - It cannot extend another class or another enum. Every enum implicitly extends the internal
      `Enum` class, and enums are effectively final.
    - It cannot declare instance properties. Only constants are allowed.
    - It has no constructor, so you cannot initialise per-instance state.
    - Cases cannot be cloned or modified; they are immutable shared instances.
    - An enum cannot implement an interface that requires a constructor or properties, because it
      cannot provide them.

    Everything else (methods, static methods, constants, interfaces, traits, `match` support)
    behaves as you would expect.

- id: php-enums-04
  answer: |
    Yes. Enum cases are singletons: `Suit::Hearts` always refers to the one and only instance of
    that case, so `Suit::Hearts === Suit::Hearts` is `true`, and `===` works for identity checks.

    Because they are the same object, `==` and `===` both behave sensibly — there is no juggling
    risk, and you never need to compare `->value` manually. This is exactly why `match` works so
    cleanly with enums: `match` uses strict comparison, and since each case is a unique singleton
    instance, `Suit::Hearts => ...` matches only that case.

    Two practical consequences: (1) you cannot create a second "Hearts" with different state, so
    enums are safe to share globally; (2) because the instance is unique, you can use enum cases
    as array keys directly (`$map[Suit::Hearts] = ...`) and rely on identity-based lookup.

- id: php-oop-01
  answer: |
    Constructor property promotion (PHP 8.0) lets you declare a constructor parameter together
    with a property visibility, type, and (optionally) a default, and PHP automatically assigns it
    to a property of the same name:

        public function __construct(
            private string $name,
            protected int $age = 0,
        ) {}

    This replaces the two-step boilerplate of (a) declaring the property on the class and (b)
    writing `$this->name = $name;` inside the constructor body. It removes the duplicated type
    and name, so the property declaration and the assignment can no longer drift apart.

    Notes: promoted properties must be typed (you cannot promote an untyped property), they can be
    `public`/`protected`/`private`, and a promoted parameter with a default becomes a property with
    that default. Promotion also works with `readonly` (8.1) and with union/intersection types. It
    does not change the runtime behaviour — it is purely a way to eliminate repetition.

- id: php-oop-02
  answer: |
    `readonly` properties (PHP 8.1): a property that may be written exactly once and never again.
    Rules:
    - It must have a type (you cannot declare an untyped readonly property).
    - It cannot have a default value, because the value must be supplied at initialisation.
    - It can only be initialised from within the class that declares it. Initializing an inherited
      readonly property from a subclass that does not declare it fails with
      "Cannot initialize readonly property ... from scope ...".
    - Any second write throws `Error: Cannot modify readonly property`.

    `readonly` classes (PHP 8.2): applying `readonly` to the class makes *every* property readonly,
    including promoted constructor properties. You may no longer declare a non-readonly property in
    a readonly class. So `readonly class Point { public function __construct(public int $x, public
    int $y) {} }` gives you two immutable properties with one keyword.

    What marking the whole class adds: it guarantees immutability across the entire object rather
    than property by property, and it lets you promote constructor parameters as readonly without
    repeating the modifier. It is the standard tool for value objects / DTOs that must never mutate
    after construction.

- id: php-oop-03
  answer: |
    `self` is a compile-time (early-binding) reference to the class where the code is physically
    written. Inside a parent method, `self::` always means the parent, regardless of who was
    called.

    `static` is a runtime (late-binding) reference to the class the method was actually invoked on.
    `static::` resolves to the called class, so a parent method using `static::` behaves
    polymorphically.

    `$this` is the current object instance, available in non-static methods. It is the runtime
    receiver, and `$this::class` / `get_class($this)` give the runtime class.

    Late static binding (added in PHP 5.3) solves the problem that early binding hard-codes the
    defining class. Before LSB, a shared base method could not do `new self()` and expect the child
    class, nor could it call a child's overridden constant or method through the base implementation.
    With `static::`, the base class can write generic factory or template-method code that
    dispatches to the actual child:

        class Base { public static function make(): static { return new static(); } }
        class Child extends Base {}
        Child::make(); // returns a Child, not a Base

    So: `self` = where the code lives, `static` = who called it, `$this` = the instance.

- id: php-oop-04
  answer: |
    Both were introduced in PHP 8.4.

    Asymmetric visibility lets the getter and setter of a property have different visibilities:
    `public private(set) string $name`. The property reads publicly but can only be written from
    inside the class. This replaces the old pattern of a public property plus a separate setter, or
    a private property with public getters.

    Property hooks let you define `get` and `set` blocks directly on a property:
    `public string $name { get => ucfirst($this->raw); set => $this->raw = $str; }`. The hooks run
    transparently on every read and write, with real type checking.

    What they let you avoid:
    - `__get` / `__set` / `__call` magic methods, which are untyped, invisible to static analysis,
      and hard to trace. Property hooks are typed and explicit.
    - The private-field-plus-accessor-methods boilerplate for encapsulation.
    - Manual validation in setters, since hooks can normalise or reject values with a real type.
    - Exposing internal state while still allowing controlled mutation — you get read access
      without write access without writing two members.

- id: php-oop-05
  answer: |
    `#[\Override]` (PHP 8.3) is an attribute you place on a method that you intend to override a
    parent method. If the method does not actually override anything — because the parent renamed
    it, removed it, or changed its signature — PHP raises a fatal error at compile time instead of
    silently creating a new, unrelated method.

    The bug class it catches: signature drift during refactoring. You rename a parent method or
    change its parameters, and every child implementation quietly stops being an override and
    becomes dead code that is never called through the parent's contract. Without the attribute,
    that failure is silent and only surfaces at runtime (or never). With `#[\Override]`, the
    mismatch is a hard error the moment you compile, so the refactor breaks loudly at the right
    place.

    It is a pure compile-time check with no runtime cost, and it complements (rather than replaces)
    interface-based contracts — it protects inheritance hierarchies where there is no interface
    forcing the shape.

- id: php-closures-01
  answer: |
    A closure `function () use ($x) { ... }` captures variables explicitly: you list each variable
    in a `use` clause, and each is captured by value at the moment the closure is created unless
    you prefix it with `&` to capture by reference. Without a `use` clause the closure sees only
    its own parameters and superglobals — not the surrounding scope.

    An arrow function `fn ($x) => $expr` captures variables implicitly and automatically: any
    variable from the enclosing scope that the expression uses is captured by value, with no
    `use` clause (and you may not write one — it is a syntax error). Arrow functions also bind
    `$this` automatically when created inside a class method, which a plain closure does not.

    Other differences: an arrow function body is a single expression (no braces, no statements),
    and the return type is inferred from the expression. A closure can have a multi-statement body
    and an explicit `return`.

    Practical consequence: arrow functions are the concise choice for short callbacks
    (`array_map(fn($n) => $n * 2, $a)`), where implicit capture removes the boilerplate `use`
    list; closures are the choice when you need statements, explicit `use` lists, or by-reference
    capture.

- id: php-closures-02
  answer: |
    First-class callable syntax (PHP 8.1) is the `...` suffix applied to a callable expression:
    `strlen(...)`, `$obj->method(...)`, `Foo::bar(...)`, `self::baz(...)`, or `$closure(...)`.

    It produces a `Closure` object that wraps the referenced function or method, with the same
    signature and behaviour. It is equivalent to `Closure::fromCallable('strlen')` or
    `$obj->method(...)`, but shorter and resolved at compile time.

    Key properties of the produced Closure:
    - It is a real `Closure`, so you can pass it anywhere a callable is accepted, store it, or
      call it later: `$f = strlen(...); $f("abc"); // 3`.
    - For methods, the closure is bound to the appropriate scope, so it can access private and
      protected members of the owning class.
    - It preserves the original function's parameter list and return type, so it works with
      reflection and with typed call sites.
    - It works for closures too, giving you a rebindable copy.

    Typical uses: passing a method as a callback without a wrapper closure, building registries of
    callables, and deferring a call.

- id: php-closures-03
  answer: |
    `Closure::bind(Closure $cb, ?object $newThis = null, object|string|null $newClass = null)` is
    the static form; `$closure->bindTo($newThis, $newClass)` is the instance form. Both return a
    *new* Closure — they do not mutate the original.

    `$newThis` sets the `$this` available inside the closure (pass `null` for a static closure).
    `$newClass` sets the *scope*, i.e. which class's private and protected members are accessible.
    If you omit `$newClass`, the scope defaults to the class of `$newThis` (or the closure's
    original class if `$newThis` is null).

    Effect inside the closure: `$this` refers to `$newThis`, and the closure can read and write
    private and protected properties and call private/protected methods of the scope class. This is
    the standard mechanism for "scope juggling" — temporarily borrowing another object's private
    state, which is why it is often used in testing, ORM hydration, and proxy/decorator code.

    Caveats: a static closure (one declared without `$this`) cannot be bound to an object; binding
    to a scope you are not authorised for still respects visibility, so you cannot reach a class's
    private members from an unrelated scope. Also, in PHP 8.1+ you can bind to a class name string
    to change only the scope while keeping `$this` null.

- id: php-closures-04
  answer: |
    `use ($x)` captures `$x` by value: the closure receives a copy of `$x`'s value at the moment
    the closure is created. If `$x` is changed afterwards, the closure still sees the old value.

    `use (&$x)` captures `$x` by reference: the closure holds a live reference to the original
    variable. If `$x` changes after the closure is defined, the closure sees the new value on its
    next invocation, and writes the closure makes to `$x` are visible outside.

    Practical consequence: by-value capture is what you want for stable inputs (the closure is a
    snapshot), and by-reference capture is what you want for mutable accumulators or counters
    shared between the closure and its caller.

    One nuance: objects are always captured by handle, so `use ($obj)` gives the closure the same
    object instance — mutating the object's properties is visible either way, even without `&`.
    Only scalar/array *values* differ between the two forms.

- id: php-error-01
  answer: |
    The root is the `Throwable` interface. Two things implement it:
    - `Error` — internal PHP errors caused by the program itself: `TypeError`,
      `ArgumentCountError`, `DivisionByZeroError`, `AssertionError`, `ParseError` (which extends
      `Error`), and the base `Error`. These signal bugs and are generally not meant to be caught
      and recovered from.
    - `Exception` — the base class for userland/external errors. `RuntimeException` and
      `LogicException` extend `Exception`, and all your custom exceptions extend one of those.

    Both provide `getMessage()`, `getCode()`, `getFile()`, `getLine()`, `getTrace()`,
    `getPrevious()`, and `__toString()`.

    To catch both, use `catch (Throwable $e)` — it catches `Error` and `Exception` alike. To
    handle them differently, write separate blocks:

        try { ... }
        catch (ValidationError $e) { /* domain */ }
        catch (Exception $e) { /* expected runtime failures */ }
        catch (Error $e) { /* programmer error — log and rethrow */ }

    Note that `catch (Exception $e)` does *not* catch `Error`, and `catch (Throwable $e)` does.
    Also note that fatal errors like `E_ERROR` and parse errors are not `Throwable`s at all and
    cannot be caught.

- id: php-error-02
  answer: |
    `finally` runs after the `try`/`catch` blocks complete, regardless of whether an exception was
    thrown, caught, or not thrown at all. It also runs if the `try` or `catch` block exits via
    `return`, `break`, or `continue`. The one exception is `exit`/`die`: if you call `exit()`
    inside a `try`, the `finally` block does not run (only shutdown functions do).

    If both the `try` (or `catch`) and the `finally` block contain a `return`, the `finally`
    block's return wins — its value is what the function returns, and the earlier return value is
    discarded. The same precedence applies to a `throw` in `finally`: it replaces whatever was
    in flight.

    Related semantics:
    - If `finally` throws, the original exception is replaced (it is not automatically chained, so
      you lose the original unless you chain it explicitly).
    - A `return` inside `finally` also suppresses any pending exception from `try`/`catch`.
    - `finally` is the right place for cleanup that must happen on every path: closing files,
      releasing locks, restoring state.

- id: php-error-03
  answer: |
    Define a custom exception by extending a built-in one — usually `Exception`, or more precisely
    `RuntimeException` for runtime failures or `LogicException` for programmer errors:

        class PaymentFailed extends RuntimeException {}

    Then chain the lower-level exception by passing it as the second constructor argument (the
    `$previous` argument):

        try {
            $result = $gateway->charge($amount);
        } catch (GatewayException $e) {
            throw new PaymentFailed("Charge failed for order {$id}", 0, $e);
        }

    The original is then reachable via `getPrevious()` (or `getCause()` in newer PHP), and it
    appears in the trace as the nested cause.

    Why chain: the domain exception tells the caller *what business rule broke* in terms they
    understand, while the previous exception preserves *why it actually broke* — the original
    message, code, file, line, and stack trace. Without chaining you throw away the root cause and
    debugging becomes guesswork. Chaining also lets a top-level handler log the full causal chain
    while the application code only ever deals with domain-specific types.

- id: php-error-04
  answer: |
    `set_error_handler` intercepts PHP errors (warnings, notices, deprecations) as they occur and
    hands them to your callback, which returns `true` to suppress PHP's normal handling or `false`
    to let it proceed. It is an error-handling *hook*, not an exception mechanism — the error never
    becomes a `Throwable` on its own.

    `try`/`catch` only catches things that are actually thrown as `Throwable` objects. It cannot
    see a warning that PHP merely emits.

    Crucially, `set_error_handler` cannot catch fatal errors (`E_ERROR`, parse errors) or errors
    raised before the handler is installed, and the callback runs without access to the local
    variables of the code that failed — you only get the error number, message, file, and line.

    To make warnings catchable, install a handler that throws:

        set_error_handler(function (int $no, string $str, string $file, int $line): bool {
            throw new ErrorException($str, 0, $no, $file, $line);
        });

    `ErrorException` is a built-in class, so no extension is needed. After this, a warning from
    `fopen` becomes a catchable `ErrorException`. Restore normal behaviour with
    `restore_error_handler()`. Note the handler must be installed before the warning is produced,
    and that throwing from inside the handler means the error is converted rather than merely
    logged.

- id: php-arrays-01
  answer: |
    PHP has one `array` type, but it is really an ordered map (a hash table with insertion order
    preserved), not a C-style array. "List" and "associative array" are conventions, not distinct
    types.

    A *list* is an array whose keys are the consecutive integers `0, 1, 2, ...` in order — a
    sequence. `array_is_list($a)` (PHP 8.1) tests for exactly this. A *associative array* uses
    string keys (or non-sequential/non-zero-based integer keys) to label values.

    Internally, a PHP array is a hash table: a bucket array plus a linked list for collisions, and
    for dense integer keys `0..n-1` it also keeps a packed integer-indexed portion so list access
    is fast. Keys may be `int` or `string`; everything else is coerced. Values may be of any type,
    including other arrays (giving multidimensional structures) and objects.

    Because it is an ordered map, iteration follows insertion order, `count()` is O(1), and the
    "list vs. associative" distinction only matters for your own code's expectations — the engine
    treats both the same way.

- id: php-arrays-02
  answer: |
    Spread/unpacking: `[...$a, ...$b]` merges arrays. Since PHP 8.1 this also works for
    string-keyed arrays — string keys are carried over and later arrays overwrite earlier ones for
    duplicate keys. Before 8.1 only integer keys were unpacked, and string keys were dropped. The
    same `...` works in function calls (`f(...$args)`) and, with named arguments, for passing a
    set of named values.

    Destructuring with `list()` or `[...]` assigns from an array to variables:
    - Positional: `[$a, $b] = $arr;` takes elements by index (0, 1, ...), not by key. You can skip
      with a comma: `[, $b] = $arr;`.
    - Keyed: `['name' => $name, 'age' => $age] = $arr;` maps specific string keys to variables.
      Missing keys leave the variable undefined (or use `??` defaults).
    - You can mix both: `[$first, 'meta' => $meta] = $arr;`.
    - Defaults are allowed: `[$a, $b = 10] = $arr;`.
    - Nesting works: `[['a', 'b'], ['c']] = $arr;`.
    - `list()` and `[]` are interchangeable for destructuring; `list()` is the older syntax.

    Note that destructuring is positional unless you name keys, which is the classic source of
    bugs when an array's key order changes.

- id: php-arrays-03
  answer: |
    PHP arrays are value types implemented with copy-on-write. When you assign `$b = $a`, PHP does
    not copy the element storage; it increments a reference count on the underlying zval so both
    variables point at the same array. The actual data is duplicated only when one side is mutated
    (a write), at which point the array is "separated" and each side gets its own copy.

    Passing an array to a function behaves the same way: the parameter receives a reference to the
    same array, and a copy is made only if the function modifies it. So passing large arrays is
    cheap as long as you do not write to them.

    This differs from `&` references, which create a true alias: `$b = &$a` makes `$b` and `$a`
    two names for the same zval. A write through either name is visible through the other, and the
    reference survives assignment and function boundaries (if you pass by reference). Unlike
    copy-on-write, there is no separation — the two variables can never diverge.

    Objects are a third case: they are always handles, so `$b = $a` for an object shares the same
    instance regardless of COW, and mutating the object is visible through both names. The
    practical rule: arrays and scalars are values (COW), objects are references (shared identity),
    and `&` is an explicit alias you must ask for.

- id: php-arrays-04
  answer: |
    PHP coerces array keys to `int` when the key is a "canonical" decimal integer string, and to
    `int` for booleans; everything else stays a string.

    - `"1"` → int `1`. A string that is a canonical integer becomes an integer key.
    - `1.9` → int `1`. Floats are truncated toward zero when used as keys. Note that in PHP 8.1+
      this lossy float-to-int conversion emits a deprecation notice, so `1.9` as a key is
      discouraged; the resulting key is still `1`.
    - `true` → int `1` (and `false` → int `0`).
    - `null` → the empty string `""`.

    Important non-coercions: `"01"` stays the string `"01"` (not canonical), `"1e3"` stays a
    string (scientific notation is not a canonical integer), `" 1"` stays a string (whitespace is
    not allowed), and `"1.0"` stays a string. So `$a["01"]` and `$a[1]` are different keys.

    Consequence: numeric-string keys and integer keys can collide or not collide depending on
    canonicality, which is a common source of subtle bugs when mixing string and int keys.

- id: php-null-01
  answer: |
    `??` (null coalescing) returns the left operand if it exists *and is not null*; otherwise it
    returns the right operand. It suppresses the "undefined variable" notice for the left side, so
    `$undefined ?? 'default'` is safe.

    `?:` (the short ternary, or "elvis") returns the left operand if it is *truthy*; otherwise the
    right. It does not special-case null or undefined — it just tests truthiness. On an undefined
    variable it still emits an E_WARNING in PHP 8.

    The key difference is what counts as "missing": `??` checks for null/not-set, `?:` checks for
    falsy. So with `$x = 0`: `$x ?? 'd'` gives `0`, but `$x ?: 'd'` gives `'d'`. With `$x = ""`:
    `?? ` gives `""`, `?:` gives `'d'`. With `$x = null`: both give `'d'`.

    They also differ in precedence: `??` binds tighter than `?:`, so `$a ?: $b ?? $c` parses as
    `$a ?: ($b ?? $c)`. And `??` chains (`$a ?? $b ?? $c`), whereas `?:` does not chain usefully.

    Rule of thumb: use `??` for "use this unless it's null/absent", `?:` for "use this unless it's
    falsy".

- id: php-null-02
  answer: |
    The nullsafe operator `?->` (PHP 8.0) evaluates the left side; if it is `null`, the whole
    expression short-circuits to `null` and nothing to the right is evaluated. If it is not null,
    it behaves exactly like `->`.

    In a chain like `$a?->b()->c`, short-circuiting means: if `$a` is `null`, then `b()` is never
    called and `->c` is never evaluated — the entire expression yields `null`. The short circuit
    applies to the whole chain from the point of the null, not just the next link. So
    `$a?->b?->c?->d` is safe at every step, and a single `null` anywhere collapses the rest.

    Practical notes:
    - `?->` works for method calls and property access, and also with `??`:
      `$user?->address?->city ?? 'unknown'`.
    - It does not suppress errors from non-null values — if `$a` is a non-null object without a
      `b()` method, you still get a fatal error. It only guards against `null`.
    - It replaces the verbose `isset($a) && $a->b() === ...` pattern and is the modern way to walk
      optional nested data.

- id: php-null-03
  answer: |
    `??=` assigns the right operand to the left operand only if the left operand is `null` or is
    not set; otherwise it leaves the left operand untouched.

        $config['timeout'] ??= 30;   // sets 30 only if the key is missing or null

    The difference from `$x = $x ?? $y` is evaluation count and side effects. `$x = $x ?? $y`
    reads `$x` twice: once to test it and once to assign it. If `$x` is a function call, a
    property fetch with a magic getter, or an expression with side effects, it runs twice — and
    reading an undefined `$x` in the test position can emit a warning. `??=` evaluates `$x` only
    once, so it is both safer and cheaper, and it never warns about an undefined left operand.

    So `??=` is the correct form for "set a default if absent", and it is the idiomatic replacement
    for `if (!isset($x)) { $x = $y; }`.

- id: php-null-04
  answer: |
    `isset($x)` is `true` when the variable exists and its value is not `null`. It is `false` for
    `null` and for undefined variables, and it never emits a notice.

    `empty($x)` is `true` when the variable does not exist, or its value is `null`, `false`, `0`,
    `0.0`, `""`, `"0"`, or an empty array. It is the "falsy or missing" test.

    `$x === null` is `true` only when `$x` is exactly `null`. Unlike `isset`, it requires `$x` to
    be defined — reading an undefined `$x` emits an E_WARNING in PHP 8 — and it distinguishes
    `null` from `0`, `""`, and `false`, which `empty()` lumps together.

    A value where `isset` and `empty` disagree: `null`. `isset($x)` is `false` but `empty($x)` is
    `true` when `$x` is `null`. The same disagreement occurs for an undefined variable: `isset` is
    `false`, `empty` is `true`. For every *defined* non-null value the two agree (both `true`),
    which is why `null` and "undefined" are the only cases where they diverge.

- id: php-match-01
  answer: |
    Four differences:

    1. Comparison type: `match` uses strict (`===`) comparison; `switch` uses loose (`==`) with
       type juggling. So `match` will not match `"0"` against `0`, and `1` will not match `"1"`.
    2. Fallthrough: `switch` falls through to the next case unless you write `break`. `match` never
       falls through — it evaluates arms in order and stops at the first match, so `break` is
       neither needed nor allowed.
    3. Expression vs. statement: `match` is an expression that produces a value, so it must be
       assigned, returned, or used in an expression. `switch` is a statement with no value.
    4. Unmatched values: if no `match` arm matches and there is no `default`, `match` throws an
       `UnhandledMatchError`. `switch` simply does nothing when nothing matches.

    Additional details: `match` arms can be comma-separated lists (`1, 2, 3 => ...`), the arms are
    evaluated top to bottom with first-match-wins, and `match` does not support `continue` or
    `break` targeting enclosing loops. Because it is strict and exhaustive-friendly, `match` is
    usually the safer default for value dispatch.

- id: php-match-02
  answer: |
    Because `match` compares with `===`, the subject must be exactly the same type and value as the
    arm. That produces surprises a loose `switch` would not:

    - `match($x) { 0 => 'zero' }` does not match `"0"`, `false`, `null`, `""`, or `[]`. In a
      `switch`, `0 == "0"` and `0 == false` would all match.
    - `true` matches only the boolean `true`, not `1` or `"1"`. So `match($flag) { true => ... }`
      fails if `$flag` is `1`.
    - Numeric strings never match integers: `"1"` does not match `1`, and `"01"` does not match
      `1`.
    - `null` matches only `null`, not `0`, `""`, or `false`.
    - An unmatched value throws `UnhandledMatchError` rather than silently doing nothing, so a
      value that a `switch` would quietly skip now crashes.

    The practical consequence: if your subject's type is uncertain (loose input, mixed types from
    an API), `match` will reject values that `switch` would have accepted, and you must either
    normalise the input first or add explicit arms for the variants you expect.

- id: php-match-03
  answer: |
    `switch` is still the better fit when:

    - You need loose comparison or type juggling — for example comparing a string from user input
      against several numeric or boolean-looking values, where `==` semantics are what you want.
    - You need deliberate fallthrough: grouping several cases that share a body but also want to
      run additional code between cases, or using `break`/`continue` with a level to control an
      enclosing loop (`continue 2`).
    - You are inside a loop and want `continue`/`break` to affect the loop rather than just select
      a value. `match` cannot do this.
    - You want "no match = do nothing" semantics without an exception. `match` throws
      `UnhandledMatchError` when nothing matches and there is no `default`, which can be
      undesirable for optional dispatch.
    - The arms have side effects and you are not using the return value, in which case the
      expression nature of `match` buys you nothing.
    - You are writing long, legacy-style control flow where readability favours the familiar
      `switch`/`case`/`break` shape.

    Otherwise prefer `match`: it is stricter, exhaustive-friendly, and returns a value.

- id: php-match-04
  answer: |
    Use `match(true)` as the subject and put the conditions in the arms:

        $label = match(true) {
            $score >= 90 => 'A',
            $score >= 80 => 'B',
            $score >= 70 => 'C',
            default      => 'F',
        };

    Why it works: `match` compares the subject against each arm with strict `===`. With the subject
    being the boolean `true`, the first arm whose condition evaluates to `true` matches, because
    `true === true`. Arms are evaluated top to bottom and the first match wins, exactly like an
    if/elseif chain — so order matters and the most specific condition must come first.

    The advantage over if/elseif: `match` is an expression, so it returns a value directly instead
    of requiring assignment inside branches, and it is exhaustive-checked in the sense that an
    unmatched set of conditions throws `UnhandledMatchError` unless you supply `default`. Each
    condition is an arbitrary expression, so you can combine comparisons, function calls, and
    boolean operators freely.

    Caveat: because comparison is strict, the conditions must evaluate to actual booleans — a
    condition returning `1` or `"yes"` will not match `true`.
```
