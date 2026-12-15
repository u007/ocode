- id: php-types-01
  answer: |
    `declare(strict_types=1)` enables strict scalar typing for a file. It must be the very first statement in the file (only whitespace/comments and an opening `<?php` tag may precede it), e.g. `declare(strict_types=1);`.

    In strict mode, calls made from that file do not coerce scalar arguments: passing a numeric string `"1"` to an `int` parameter is a `TypeError` instead of being converted to `1`, a string is not converted to `int`/`float`/`bool`, and an `int` is not converted to a `string`, subject to allowed widening such as `int` being accepted for `float`. Return types declared in that file are likewise enforced strictly.

    In the default coercive ("weak") mode, PHP performs juggling/coercion for scalar parameters and returns where the declared type permits it, e.g. `"42"` becomes `42` and `1` becomes `"1"`. Note that strictness is determined by the file making the call for arguments, not by the file defining the function being called.
- id: php-types-02
  answer: |
    `==` is loose equality: it compares values after type juggling/coercion. `===` is identity: the operands must have the same type and the same value, with no coercion (`1 === "1"` is `false`, `1 == "1"` is `true`).

    Surprising juggling example: in PHP, `"0e123"` and `"0e456"` are both numeric strings interpreted as `0.0` when compared loosely, so `"0e123" == "0e456"` is `true` even though the strings differ (`0e...` is scientific notation for zero times a power of ten). Another classic case is `true == "any non-empty string"` being `true`. These surprises are why `===` is preferred unless deliberate juggling is wanted.
- id: php-types-03
  answer: |
    A union type `A|B` (PHP 8.0+) means the value may be `A` or `B`; a function accepting `int|string` accepts either, and a union return type may return either. An intersection type `A&B` (PHP 8.1+) means the value must satisfy all listed types simultaneously, classically two interfaces (`Iterator&Countable`), and a parameter must be an instance of both. DNF types (PHP 8.2) allow combining them, e.g. `(A&B)|C`.

    A nullable type `?T` is shorthand for `T|null`: it allows values of type `T` or `null`. `?string` is exactly equivalent to `string|null`, except that `?T` is only shorthand for a single type plus `null`, whereas unions are more general (e.g. `int|string|null` must be written as a union).
- id: php-types-04
  answer: |
    `never` (PHP 8.1+) means the function never returns normally: every code path must end by throwing an exception, calling `exit`/`die`, or otherwise terminating, e.g. a function that only throws. Use it when execution must not continue past the call.

    `void` means the function returns no usable value: it may have a bare `return;` or fall off the end (implicitly returning `null` internally), but must not `return <expression>;`. Use it for procedures/side-effect-only functions.

    `mixed` (PHP 8.0+) is the top type: every value, including `null`, arrays, and objects, is `mixed`. It is implicit if no type is declared, and appropriate only when a parameter/return genuinely accepts anything. `mixed` is the opposite extreme of `never` in a sense: `never` values can never occur as a returned value, while `mixed` accepts everything.
- id: php-types-05
  answer: |
    Typed class constants (added in PHP 8.3) let you declare a type on a class constant: `public const string NAME = 'value';` or `protected const int LIMIT = 10;`, just as with properties and parameters.

    The key override rule is invariance: when a subclass overrides a typed constant, it must declare exactly the same type. It may not widen (`int` to `mixed`) or narrow (`string` to a string-backed enum type) the type, because the type must be compatible in both directions for existing code referencing the constant through the parent class.
- id: php-enums-01
  answer: |
    A pure enum (PHP 8.1) has no backing value: `enum Suit { case Hearts; case Spades; }`. Its cases are identified only by name; there is no scalar value to store. A backed enum declares a scalar backing type and gives each case a value: `enum Suit: string { case Hearts = 'H'; case Spades = 'S'; }` (backing types are only `string` or `int`).

    You need a backed enum when cases must round-trip through storage or the outside world — a database column, JSON/API payload, config file, or CLI input — so that a plain `string`/`int` can be converted back to the case with `from()`/`tryFrom()` and the case can be exposed as `->value`. If the enum never leaves PHP, a pure enum is simpler and avoids inventing values.
- id: php-enums-02
  answer: |
    `Cases()` — properly `cases()` — is a static method available on all enums that returns a list of all enum cases: `Suit::cases()` returns `[Suit::Hearts, Suit::Spades, ...]` in declaration order.

    `from()` and `tryFrom()` exist only on backed enums and convert a backing value back to a case: `Suit::from('H')` returns `Suit::Hearts`. They differ on an invalid value: `from()` throws a `ValueError` if no case has that backing value, whereas `tryFrom()` returns `null` instead of throwing. Use `from()` when the value is trusted/must be valid, and `tryFrom()` when invalid input should be handled gracefully (e.g. user-supplied data).
- id: php-enums-03
  answer: |
    Yes. An enum can declare methods (including `static` and `abstract`/`final` methods), class constants, and can implement interfaces (and use traits). This lets you attach behaviour to cases, e.g. a `color()` method or a `label()` implementation of an interface.

    Key restrictions versus a normal class: enums are implicitly `final` (cannot be extended, and cannot extend anything), cannot have instance properties (no per-case mutable/extra state beyond name and backing value), cannot be instantiated with `new` — cases are pre-created singletons and cloning/serialization of cases is prevented — and their cases must be declared with `case`. A backed enum's backing value is immutable.
- id: php-enums-04
  answer: |
    Yes — they are the same instance. Enum cases are singletons: `Suit::Hearts` always refers to one unique, pre-allocated object, so `$a === $b` and `$a == $b` are both `true` when both hold `Suit::Hearts`.

    This makes identity comparison safe and cheap: you can compare cases reliably with `===` (and that's what `match` uses internally, since `match` compares with `===`). In a `match` expression, the arm `Suit::Hearts => ...` will match a variable holding that same case, without needing `->value` or `->name` comparisons.
- id: php-oop-01
  answer: |
    Constructor property promotion (PHP 8.0) declares and initializes a class property directly from a constructor parameter. Writing:

    ```php
    public function __construct(
        private string $name,
        protected readonly int $age,
    ) {}
    ```

    automatically creates properties `$name` and `$age` and assigns the arguments to them.

    It replaces the boilerplate of declaring each property separately at the top of the class and then assigning `$this->name = $name;` etc. body lines in the constructor. A promoted parameter without a visibility modifier (plain `string $name`) remains an ordinary local parameter and does not create a property.
- id: php-oop-02
  answer: |
    A `readonly` property (PHP 8.1) may be written to exactly once — during initialization, from the scope where it is declared (typically the constructor of the declaring class, or via promotion) — and can never be modified afterwards; any later write throws an `Error`. This includes "initializing once" semantics: an uninitialized `readonly` property can still be set once lazily, but once set it is frozen. `readonly` properties must be typed (no implicit `mixed` by omitting the type).

    A `readonly` class (PHP 8.2) marks every instance property implicitly `readonly` in one declaration, so all properties are write-once without typing `readonly` on each. It also makes the class implicitly `final` in effect for extension purposes (a readonly class cannot be extended by a non-readonly subclass), properties cannot be untyped, and `static` properties are not allowed in a readonly class. Use it when the whole object is meant to be an immutable value object.
- id: php-oop-03
  answer: |
    `$this` is the current object instance: `$this->method()` and `$this->property` access this object's members.

    `self` refers to the class in which the code is written, resolved at compile time: `self::CONSTANT` or `new self` means that specific class, even if the method was called on a subclass.

    `static` is a late-static-binding keyword: `static::CONSTANT`, `static::method()`, and `new static` resolve against the class through which the call was actually made (the "late" class), not the class where the code is defined.

    Late static binding solves the inheritance problem where a parent-class method needs to behave in terms of the child class: e.g. a factory method in a base class written as `return new static();` creates an instance of the subclass when called as `Child::make()`, whereas `new self()` would always create the base class. Similarly `static::create()` dispatches to a subclass override, while `self::create()` stays bound to the defining class.
- id: php-oop-04
  answer: |
    Asymmetric visibility and property hooks were both introduced in PHP 8.4.

    Asymmetric visibility lets the read visibility and write visibility of a property differ, e.g. `public private(set) string $name;` (publicly readable, writable only from inside the class) or `private(set)` forms, and `public protected(set)`. This expresses "readable by everyone, mutable only internally" directly in the property declaration.

    Property hooks let you define `get` and/or `set` blocks inside a property declaration:

    ```php
    public string $fullName {
        get => $this->first . ' ' . $this->last;
        set { /* validate/normalise */ $this->first = ...; }
    }
    ```

    What they let you avoid: getters/setters as separate methods and magic methods (`__get`/`__set`), plus the boilerplate of hand-written accessor pairs. Hooks can also implement virtual/computed properties, lazy initialization, validation/normalisation on write, and read-only access, while keeping normal property access syntax at call sites.
- id: php-oop-05
  answer: |
    `#[\Override]` (PHP 8.3) is an attribute you place on a method that is intended to override a method from a parent class or an implemented interface:

    ```php
    class Child extends Parent {
        #[\Override]
        public function render(): string { ... }
    }
    ```

    It has no runtime effect on dispatch, but the engine validates it: if the marked method does not actually override any parent/interface method, PHP raises a fatal error. The class of bug it catches is stale/accidental "overrides" — a typo'd method name, a parent method that was renamed or removed, or a signature change where you believed you were overriding but were silently adding a new, never-called method. It turns those latent bugs into immediate failures.
- id: php-closures-01
  answer: |
    A classic closure captures variables explicitly with `use`: `function () use ($x) { ... }`. By default `$x` is captured by value — a copy of its value at the moment the closure is created — unless you write `use (&$x)` to capture by reference. Variables not listed in `use` are not available inside (it has its own local scope), and the closure body can contain multiple statements.

    An arrow function (`fn`) automatically captures by value: it can use any variable from the enclosing scope without listing it, copying it at definition time, and it consists of a single expression whose value is implicitly returned: `$double = fn($n) => $n * $x;`. Arrow functions cannot have `use` lists, cannot be by-reference captures, and the body is one expression (no statements). Note both automatically bind `$this` when defined inside a method and the closure uses `$this`.
- id: php-closures-02
  answer: |
    The first-class callable syntax (PHP 8.1) writes an eligible callable followed by `...`: `$f = strlen(...);` or ` $f = $obj->method(...);` / `ClassName::method(...)`. It produces a `Closure` object that wraps that callable with the remaining parameters left open, equivalent to writing `fn(...$args) => strlen(...$args)` by hand.

    Calling the resulting closure forwards all arguments: `$f('hello')` calls `strlen('hello')` and returns `5`. It is mainly a concise way to obtain a closure for passing as a callback, e.g. `array_map(strtolower(...), $items)` or passing `[$this, 'method'](...)`-style callables.
- id: php-closures-03
  answer: |
    `Closure::bind($closure, $newThis, $scope)` returns a new closure (the original is unmodified) copied from the given closure but bound to a different `$this` object and to a different scope (a class name/string or object whose private/protected members become accessible). `$scope` may be `null`/`'static'` for no class scope.

    `$closure->bindTo($newThis, $scope)` is the instance-method equivalent of `Closure::bind()`: it binds the closure to `$newThis` and optionally to `$scope`. This changes `$this` inside the closure to the new object and changes which class's private/protected properties and methods the closure can access (its "scope"), e.g. to let a closure defined elsewhere operate on another object's private state.
- id: php-closures-04
  answer: |
    `use ($x)` captures `$x` by value: the closure gets a snapshot copy taken when the closure is defined. If `$x` changes afterwards, the closure still sees the old value; changes made to `$x` inside the closure affect only its local copy.

    `use (&$x)` captures by reference: the closure shares the same variable storage. If `$x` changes after the closure is defined (but before it is called), the closure sees the new, current value; and assignments to `$x` inside the closure modify the outer `$x` and remain visible after the closure returns.

    Example: `$x = 1; $f = function () use ($x) { return $x; }; $x = 2; $f();` returns `1`, while with `use (&$x)` it returns `2`.
- id: php-error-01
  answer: |
    All throwables implement the `Throwable` interface at the top of the hierarchy, which splits into two branches:

    - `Exception`: for exceptional runtime conditions that code can reasonably anticipate and handle — logic errors, I/O failures, domain errors, and the SPL exceptions (`RuntimeException`, `InvalidArgumentException`, etc.).
    - `Error`: for engine-level, usually unrecoverable problems — `TypeError`, `ArgumentCountError`, `ValueError`, `DivisionByZeroError`, calling a method on `null`, too few arguments, etc.

    Both `Error` and `Exception` implement `Throwable` (with methods like `getMessage()`, `getCode()`, `getTrace()`), but neither extends the other, so `catch (Exception $e)` will not catch an `Error`. To catch both, catch the interface: `catch (Throwable $e) { ... }` — a single catch block that handles either branch.
- id: php-error-02
  answer: |
    `try` runs protected code; if a throwable is thrown, matching `catch` blocks are tried in order. `finally` runs unconditionally after the `try`/`catch` completes — whether it finished normally, hit a `catch`, executed a `return`, `break`, or `continue`, or is propagating an uncaught exception — before control actually leaves the statement (this is the place for cleanup like closing files/connections). The exception is `finally`'s only escape: `exit`/`die` or a fatal error can prevent it.

    If both the `try`/`catch` and the `finally` block contain a `return`, the `finally` block's `return` wins: execution uses the `finally` return value, overriding the earlier `try`/`catch` return. Worse, a `return` (or new throwable) in `finally` suppresses any in-flight exception, swallowing it silently — which is why `return` in `finally` is discouraged.
- id: php-error-03
  answer: |
    Define a custom exception by extending `Exception` (or a more specific SPL exception such as `RuntimeException`/`InvalidArgumentException`) and pass the lower-level throwable as the `$previous` argument to the parent constructor:

    ```php
    class PaymentFailedException extends RuntimeException {
        public function __construct(string $msg, ?Throwable $previous = null) {
            parent::__construct($msg, 0, $previous);
        }
    }
    try { /* low-level call */ }
    catch (LowLevelException $e) {
        throw new PaymentFailedException('Payment failed', $e);
    }
    ```

    Chaining preserves the root cause: `getPrevious()` gives you the original exception (with its message and stack trace) while the wrapper presents a domain-level type that callers can catch specifically. It lets you translate internal/vendor exceptions into your own API's exception vocabulary without losing debugging information.
- id: php-error-04
  answer: |
    `try`/`catch` catches `Throwable`s — objects thrown with `throw` that implement `Throwable` (`Exception` and `Error` branches). It does not catch PHP engine diagnostics such as warnings, notices, and deprecations, which are emitted as error messages (governed by `error_reporting`/`display_errors`), not as throwables.

    `set_error_handler($handler)` installs a custom handler invoked for warnings/notices/deprecations (respecting the current `error_reporting` mask and `@` suppression): the handler receives the severity, message, file, and line, and can log/convert them. It does not intercept `Throwable`s.

    To make warnings catchable as exceptions, install a handler that throws: `set_error_handler(fn($sev, $msg, $file, $line) => throw new ErrorException($msg, 0, $sev, $file, $line));`, then you can wrap calls like `fopen(...)` in `try`/`catch (ErrorException $e)`. This is a common framework practice (e.g. converting warnings into exceptions so they flow through normal exception handling); restore the previous handler afterwards with `restore_error_handler()` if needed.
- id: php-arrays-01
  answer: |
    PHP arrays are ordered maps: a single `array` type that is simultaneously a list and a dictionary. Internally it is a hash table (an ordered map) from keys — only `int` or `string` — to values, preserving insertion order. Every element is a key/value pair, even in a "list".

    A "list" is the special case where the keys are the consecutive integers `0, 1, 2, ...` (this is what PHP 8.1's `array_is_list()` checks), obtained from literals like `[1, 2, 3]` or from sequential pushes; it behaves like a vector. An "associative array" uses string keys (or a mix), like `['name' => 'Ada', 'age' => 36]`, behaving like a map/record. The same structure can mix both: `[0 => 'a', 'k' => 'b', 5 => 'c']` is one array. Iteration always follows insertion order.
- id: php-arrays-02
  answer: |
    The spread operator `...` in an array literal unpacks an array's elements into the new array: `$merged = [...$a, ...$b];`. For integer keys the values are appended and renumbered sequentially; for string keys (allowed in unpacking since PHP 8.1 — previously only lists could be unpacked), the key is preserved, and a later unpacked element with the same string key overwrites an earlier one. Before PHP 8.1, unpacking an array with string keys was an error; lists only. Spread is also used for argument unpacking in calls: `f(...$args)`.

    Keyed destructuring unpacks elements into variables by position or key: `[$first, $second] = $arr;` takes elements 0 and 1, while `['name' => $name, 'age' => $age] = $user;` extracts by string key (extra keys are ignored, missing keys raise a warning/`null`). `list()` is the older equivalent syntax: `list($a, $b) = $arr;` and `list('k' => $v) = ...` — `[...]` destructuring is the modern form, also usable in `foreach` (`foreach ($rows as ['id' => $id]) { ... }`).
- id: php-arrays-03
  answer: |
    PHP arrays are value types with copy-on-write. `$b = $a;` and passing `$a` to a function by value do not immediately copy the elements: internally both variables initially share the same underlying array storage with a reference count greater than one. A real copy is made lazily only when one of them is actually modified while still shared. Logically, though, the semantics are pass-by-value: modifying `$b` (or the parameter inside a function) triggers separation and never affects `$a` (or the caller's variable).

    A reference `&` is different: `$b =& $a;` or a by-reference parameter `function f(&$arr)` makes both names alias the same variable storage permanently, with no separation on write. Changes through one are immediately visible through the other, and the aliasing lasts until explicitly unset. References are needed for functions that must mutate the caller's array (e.g. `sort()`), at the cost of the usual aliasing surprises.
- id: php-arrays-04
  answer: |
    PHP coerces keys to `int` or `string` on insertion: `"1"` becomes the integer key `1` (a string is converted to `int` if it is a canonical decimal integer representation — note `"08"` stays a string because of the leading zero, and `"+1"`/`" 1"` also stay strings); `1.9` (float) becomes `1` (truncated toward zero); `true` becomes `1` (and `false` becomes `0`); `null` becomes the empty string `""`.

    Booleans thus collide with `1`/`0`, floats collide with their truncated integers, and `null` collides with `""` — later assignments with a coerced-equal key overwrite earlier values. Objects and arrays used as keys are illegal and raise a `TypeError`.
- id: php-null-01
  answer: |
    The null coalescing operator `$a ?? $b` returns `$a` if it is set and not `null` (`isset($a)`), otherwise `$b`. It suppresses "undefined variable/index" notices, so `$user['name'] ?? 'anon'` is safe even if the key is missing. Only `null`/undefined triggers the fallback; falsy values like `0`, `''`, or `false` are returned as-is.

    The short ternary (elvis) operator `$a ?: $b` returns `$a` if it is truthy, otherwise `$b` — it's shorthand for `$a ? $a : $b`. Here any falsy value (`null`, `false`, `0`, `0.0`, `''`, `'0'`, `[]`) triggers the fallback, and an undefined `$a` produces a warning. So `$count = 0; $count ?? 99` is `0`, whereas `$count ?: 99` is `99`.
- id: php-null-02
  answer: |
    The nullsafe operator `?->` (PHP 8.0) replaces `->` in a chain when the left-hand side may be `null`: `$a?->b()` evaluates to `null` if `$a` is `null` instead of throwing an "attempt to call method on null" `Error`.

    "Short-circuiting" means that once the chain produces `null`, the rest of the chain is skipped entirely: in `$a?->b()->c`, if `$a` is `null` (or `b()` returns `null`... strictly, in the same chain once a `?->` has short-circuited), the remaining `->b()->c` calls — including the evaluation of their arguments — are not executed, and the whole expression evaluates to `null`. The chain only short-circuits at the `?->` step; a plain `->` after a non-null intermediate value still behaves normally, and if an intermediate call returns `null` and the next access is a plain `->`, that will error — you write `?->` at each possibly-null step.
- id: php-null-03
  answer: |
    `??=` (PHP 8.0) is null-coalescing assignment: `$x ??= $y;` assigns `$y` to `$x` only if `$x` is unset or `null`; if `$x` already holds any non-null value (including `0` or `false`), it is left untouched and `$y` is not evaluated.

    Semantically it is exactly `$x = $x ?? $y;` — the difference is ergonomic: it works safely on undefined variables and nested array elements/properties (`$cfg['db']['host'] ??= 'localhost';`) without notices or writing the long form, and it communicates the "assign only if not already set" intent. There is no behavioural difference beyond that shorthand.
- id: php-null-04
  answer: |
    `isset($x)` is `true` if `$x` exists and is not `null`; `false` if `$x` is undefined or `null`. It works on undefined variables without a warning.

    `empty($x)` is `true` if `$x` is undefined or falsy: `null`, `false`, `0`, `0.0`, `''`, `'0'`, and `[]`. It is `false` for any truthy value.

    `$x === null` is a strict identity check: `true` only if `$x` is exactly `null`; for an undefined variable it raises a warning (in PHP 8, an undefined variable warning) rather than being safe like `isset`/`empty`.

    Disagreement example: with `$x = 0;`, `isset($x)` is `true` (defined, not null) while `empty($x)` is `true` (falsy). The same holds for `$x = false;` and `$x = '';`.
- id: php-match-01
  answer: |
    `match` differs from `switch` in four main ways:

    1. Comparison: `match` uses strict comparison (`===`) of the subject against each arm condition; `switch` uses loose comparison (`==`).
    2. Fallthrough: `match` arms never fall through — each arm produces a value and execution stops. `switch` falls through to subsequent cases unless `break` is used.
    3. Expression vs. statement: `match` is an expression that evaluates to a value (`$label = match($code) { ... };`), and its arms provide values. `switch` is a statement; it produces no value and its cases contain statements.
    4. Unmatched values: if no arm of a `match` matches and there is no `default` arm, it throws an `UnhandledMatchError`. An unmatched `switch` simply executes nothing (unless a `default` case is present).

    `match` arms can also list multiple conditions separated by commas, e.g. `1, 2 => 'small'`.
- id: php-match-02
  answer: |
    Because `match` compares with `===`, types must match exactly, which produces surprises relative to `switch`'s loose `==`: `match(0) { '0' => 'string zero', ... }` does not match the string arm `'0'` and may throw `UnhandledMatchError`, whereas `switch (0) { case '0': ... }` matches by juggling `"0"` to `0`. Similarly `match(0)` will not match arms `false`, `null`, `''`, or `0.0`, though a `switch` might loosely match several of these. Booleans are a classic trap: `match($status) { true => ... }` will not match `1`. And `NAN` never matches anything, even `NAN`, because `NAN !== NAN`.
- id: php-match-03
  answer: |
    `switch` is still the better fit when:

    - You need fallthrough: one case body serving several preceding case labels without duplicated code, or deliberate fallthrough behaviour.
    - The code needs statements with side effects rather than a computed value (though `match` arms can call functions, `switch` is the natural statement form).
    - Loose comparison is intended, relying on type juggling (rare, but occasionally existing behaviour).
    - No match should be a silent no-op rather than an `UnhandledMatchError` (or you don't want a `default` arm for exhaustiveness).
    - You need `break`/`continue` semantics tied to loop control flow within the cases (noting `continue` inside `switch` acts like `break`).
    - Performance/complexity of conditions: `switch` evaluating arbitrary condition expressions at each case with fallthrough is sometimes simpler than restructuring into `match` arms returning values.
- id: php-match-04
  answer: |
    You match against the literal `true` as the subject and use arbitrary boolean conditions as arm expressions:

    ```php
    $label = match (true) {
        $age < 13 => 'child',
        $age < 18 => 'teen',
        $age < 65 => 'adult',
        default => 'senior',
    };
    ```

    This works because `match` compares the subject (`true`) to each arm condition with strict comparison (`===`). Each arm condition is a boolean expression, so the first condition that evaluates to `true` matches the subject `true` exactly, and its value is returned — the same first-match-wins order as an `if`/`elseif` chain. It is useful when the conditions are heterogeneous (comparisons on different variables, ranges, function calls) rather than matching one value against constants, and it lets the chain produce a value as a single expression.
