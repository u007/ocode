- id: php-types-01
  answer: |-
    `declare(strict_types=1)` enables strict type checking for scalar type declarations
    (int, float, string, bool, and related built-in types) on function calls and return
    values made *from the file* containing the declaration. It is per-file, not per-function:
    it governs calls originating in that file, regardless of where the callee was defined,
    and does not change calls into that file's functions from other files.

    Placement: it must be the very first statement in the file (only comments, whitespace,
    and other `declare` directives may precede it; it must appear before `namespace`/`use`,
    and cannot be nested inside a function or class).

    Default (coercive) mode coerces arguments to the declared scalar type: `"5"` becomes
    `5` for an `int` parameter, `5` becomes `"5"` for `string`, `1.9` becomes `1` for `int`
    (lossy float-to-int conversion emits a deprecation notice since PHP 8.1). In strict
    mode no such coercion happens; a mismatched scalar type throws `TypeError`. One
    exception still allowed in strict mode is `int` widening to `float`. Non-scalar
    mismatch (e.g. array for `int`) throws `TypeError` in both modes.
- id: php-types-02
  answer: |-
    `==` compares values after PHP's type juggling (loose equality); `===` compares both
    value and type, with no conversion, so it also checks identity for objects.

    Surprising `==` cases: `"0" == false` is `true`; `null == ""` and `[] == false` are
    `true`; `"0e12345" == "0e67890"` is `true` because both look like scientific-notation
    numbers equal to zero (a classic weak-hash comparison flaw with MD5 strings such as
    `"240610708"` and `"QNKCDZO"`). In PHP 7, `0 == "foo"` was `true` because the
    non-numeric string was converted to `0`; PHP 8 changed this to compare as strings,
    so `0 == "foo"` is `false` while `0 == "0"` is still `true`. `===` avoids all of these.
- id: php-types-03
  answer: |-
    Union types (`A|B`, PHP 8.0) accept a value matching any one of the listed types,
    e.g. `int|string|null`. Intersection types (`A&B`, PHP 8.1) require the value to
    satisfy *all* listed types, so they are used with interfaces/classes such as
    `Countable&Iterator`; scalar types cannot be intersected. Parenthesized
    disjunctive normal form combinations like `(A&B)|C` are allowed since PHP 8.2.

    Nullable `?T` is shorthand for `T|null`: `?string` and `string|null` are equivalent.
    `?T` accepts `T` plus `null`; `?mixed` is invalid because `mixed` already includes
    `null`. Reverse-notated `?A|B` is not legal; write `A|B|null`. `void` cannot appear
    in unions; `never` can be unioned (PHP 8.1) though it is redundant there.
- id: php-types-04
  answer: |-
    `never` (PHP 8.1): the function never returns normally to its caller — it always
    throws, calls `exit`, or loops forever. A `never` function cannot contain any
    `return` statement, not even `return;`. Correct for unconditional throw/abort helpers.

    `void`: the function returns no usable value. A bare `return;` is allowed, but
    `return $x;` is not, and the call's result cannot be used. Correct for procedures
    whose purpose is side effects.

    `mixed` (PHP 8.0): the top type, accepting any value including `null`, `false`,
    resources, objects, etc. It makes an intentional "any" declaration explicit in
    parameter, return, and property positions where omitting a type would also work.
    Correct when the value truly cannot be narrowed (e.g. decoded JSON or a generic
    container); `mixed|null` and `?mixed` are redundant and invalid.
- id: php-types-05
  answer: |-
    Typed class constants were added in PHP 8.3, e.g. `public const string VERSION = '1.0';`
    or `final protected const int MAX = 10;`. They support class constant visibility,
    `final`, interfaces, and traits; `void`, `never`, and `callable` are not usable as
    constant types.

    Override rule: constant types are **invariant**. A subclass overriding a typed
    constant must declare the exact same type — it cannot narrow it to a subtype nor
    widen/remove it (unlike return types, which are covariant). Parent and child types
    must match exactly.
- id: php-enums-01
  answer: |-
    A pure enum (`enum Suit { case Hearts; ... }`) has cases that are singleton objects
    with no underlying scalar value; cases expose `->name` but not `->value`, and the
    enum has no `from()`/`tryFrom()`.

    A backed enum (`enum Suit: string` or `enum Status: int`) assigns a unique scalar
    `->value` to every case, e.g. `case Hearts = 'H';`, and gains `from()`/`tryFrom()`
    for converting scalar values back to cases. Backing types are limited to `int` and
    `string`, and all cases must use the same backing type.

    You need a backed enum whenever cases cross a boundary that speaks scalars:
    database columns, JSON payloads, HTTP/form parameters, cache keys, or interop with
    legacy int/string constants. Pure enums suffice for internal domain state that is
    never serialized as its value.
- id: php-enums-02
  answer: |-
    `Suit::cases()` is a static method available on every enum; it returns an array of
    all cases in declaration order (a list of enum singleton instances).

    `from()` and `tryFrom()` exist only on backed enums and take the scalar backing
    value (`int` or `string`). `Suit::from('H')` returns `Suit::Hearts`, or throws
    `ValueError` if no case has that value. `Suit::tryFrom('H')` returns the case or
    `null` on an invalid value, which makes it convenient for validating untrusted input.
    Passing the wrong scalar type (e.g. a float or array) raises `TypeError`; matching
    uses strict comparison, so `Status::from('1')` does not match an int-backed `1`.
- id: php-enums-03
  answer: |-
    Yes: enums can declare methods (instance and static), constants, and implement
    interfaces, and they can use traits. They can also have `private` methods and
    constants and use visibility modifiers.

    Key restrictions versus a normal class: enums are implicitly `final` and cannot
    extend anything or be extended; they cannot declare properties (instance or static)
    and therefore hold no mutable state; they cannot define `__construct` or
    `__destruct`; cases cannot be created with `new` and cannot be cloned; dynamic
    properties are forbidden. The `cases()`, `from()`, and `tryFrom()` methods are
    final. This makes each case a unique, immutable singleton value object.
- id: php-enums-04
  answer: |-
    Yes. Each enum case is a singleton instance created once per process (and
    serialization/unserialization returns that same instance). Two variables holding
    `Suit::Hearts` reference the identical object, so `$a === $b` is `true` (and
    `==` is `true`).

    `match` uses strict `===` comparison, so `match ($a) { Suit::Hearts => ... }`
    matches by case identity. This is exactly why strict comparison is safe and
    desirable for enums: there is no juggling between cases, and multiple cases can
    be listed in one arm separated by commas. Enum instances are objects, so they
    cannot be used directly as array keys; use `->name`, `->value` (backed), or
    `spl_object_id()`/`SplObjectStorage` instead.
- id: php-oop-01
  answer: |-
    Constructor property promotion (PHP 8.0) lets you declare a class property directly
    in the constructor parameter list by prefixing the parameter with a visibility
    modifier (and optionally `readonly`): `public function __construct(public string
    $name, private int $age = 0) {}`. PHP creates the declared properties and assigns
    the argument values automatically.

    It replaces the repetitive boilerplate of declaring properties at the top of the
    class and then writing `$this->name = $name; $this->age = $age;` in the constructor
    body. Promoted and ordinary parameters can be mixed; by-reference parameters and
    `var` cannot be promoted, and promoted parameters cannot use a callable type.
- id: php-oop-02
  answer: |-
    A `readonly` property (PHP 8.1) can be written exactly once, and only from within
    the scope of the class that declares it (typically in the constructor, including
    via constructor property promotion). It cannot have a default value, cannot be
    written again afterwards (not even from a subclass or external code), and cannot
    be unset. It guarantees immutability after construction.

    A `readonly` class (PHP 8.2) makes *all* declared non-static instance properties
    implicitly readonly and forbids static properties. It also enforces that any
    subclass must itself be declared `readonly`, so a subclass cannot reintroduce
    mutable properties. That is what marking the class adds: a whole-object
    immutability contract enforced across the inheritance hierarchy, useful for
    value objects and DTOs (commonly written `final readonly class`).
- id: php-oop-03
  answer: |-
    `self` refers to the class in which the method is written (bound at compile time),
    so `self::create()` calls that defining class's method even when invoked on a
    subclass. `static` refers to the class actually called at runtime (late static
    binding), so `static::create()` resolves against the invoked subclass. `$this` is
    the current object instance at runtime.

    Late static binding solves the problem of inherited static methods (and static
    calls to non-static methods) referring back to the parent class: with `new static()`
    or `static::$config` in a base-class factory, calling `Child::create()` constructs
    a `Child` and reads `Child`'s overridden constants/properties, whereas `new self()`
    would always construct the parent. `parent::` explicitly targets the parent class.
- id: php-oop-04
  answer: |-
    Both were introduced in PHP 8.4.

    Asymmetric visibility gives a property separate read and write visibility using
    the syntax `<read-visibility> <write-visibility>(set)`, e.g. `public private(set)
    string $name;` (anyone can read, only the class can write) or `public protected(set)
    int $id;`. The write visibility must be the same as or narrower than the read
    visibility.

    Property hooks put `get` and `set` logic directly on a property, e.g. `public string
    $name { get => $this->first . ' ' . $this->last; set => $this->name = trim($value); }`,
    with optional visibility on each hook and `&get` for by-reference access. A hooked
    property without a backing value becomes a virtual property.

    Together they let you avoid writing private backing fields plus explicit
    `getName()`/`setName()` boilerplate, and avoid `__get`/`__set` magic methods,
    while still enforcing read-only-from-outside semantics.
- id: php-oop-05
  answer: |-
    `#[\Override]` (PHP 8.3) is a marker attribute placed on a method to assert that it
    overrides a method in a parent class or satisfies a method from an implemented
    interface. PHP validates this when the class is loaded: if no matching parent or
    interface method exists, it raises a compile-time error (`Error: ... has #[\Override]
    attribute, but no matching parent method exists`).

    It catches signature/refactoring bugs: a typo in an overridden method name (which
    otherwise silently creates a new method), an accidentally deleted or renamed parent
    method, or wrong visibility on the override. It also documents the intent clearly
    for readers and static analysis.
- id: php-closures-01
  answer: |-
    Both capture by value by default (the current value of the variable at closure
    creation time; for objects, the object handle is copied, so both refer to the same
    object).

    A regular closure `function () use ($x) { ... }` requires an explicit `use` list,
    can capture by reference with `use (&$x)`, can contain multiple statements, and
    returns with an explicit `return`.

    An arrow function `fn () => $x + 1` automatically captures every variable from the
    enclosing scope that it uses, implicitly by value — no `use` clause. It is
    single-expression and implicitly returns that expression's value. Arrow functions
    cannot capture by reference via `use`, though they can have parameter/return type
    declarations and bind `$this` automatically.
- id: php-closures-02
  answer: |-
    First-class callable syntax (PHP 8.1) is `callableExpr(...)`, where the ellipsis
    stands for the argument list. Examples: `$fn = strlen(...)`,
    `array_map(strlen(...), $words)`, `$obj->method(...)`, `Foo::staticMethod(...)`,
    or `new Foo(...)`.

    It produces a `Closure` instance wrapping the callable, which can be stored,
    passed, invoked directly (`$fn('abc')`), and reflected like any closure. Unlike
    string or array callables, it is resolved at compile time (so invalid callables
    are caught early and IDEs/static analyzers know the signature), and when created
    from an object method it preserves the bound `$this` and class scope for visibility
    and named-argument support.
- id: php-closures-03
  answer: |-
    `Closure::bind($closure, $newThis, $newScope)` (static) and
    `$closure->bindTo($newThis, $newScope)` (instance) return a *new* closure with a
    different object binding and/or class scope; the original closure is unchanged.

    `$newThis` sets the `$this` the closure sees: an object binds it, `null` makes it
    unbound (static-like, so `$this` is unavailable). `$newScope` sets the class scope
    used for visibility checks, deciding which `private`/`protected` members the
    closure can access; `null` keeps the current scope, and `'static'` preserves the
    original scope. A closure bound to an object with that object's class scope can
    read and modify its private/protected properties and call its private methods.

    Static closures (declared with `static function`) cannot be bound to an object.
    Common use: accessing private state from outside the class or re-scoping a utility
    closure into another class's context.
- id: php-closures-04
  answer: |-
    `use ($x)` captures by value: the closure gets a snapshot of `$x`'s value at the
    moment the closure is defined. If `$x` changes afterwards in the outer scope, the
    closure still sees the old value (and writes inside the closure do not affect
    outer `$x`).

    `use (&$x)` captures by reference: the closure shares the same variable, so it
    sees later changes to `$x` made outside, and assignments inside the closure change
    the outer `$x` too.

    Caveat: with by-value capture of an object, the object handle is copied, so
    mutating the object's properties (`$x->foo = 1`) is visible through both the
    closure and the outer variable.
- id: php-error-01
  answer: |-
    All throwable things implement the `Throwable` interface, which has two branches:
    `Error` and `Exception`.

    `Error` is for engine/internal PHP errors — `TypeError`, `ValueError`, `ParseError`,
    `CompileError`, `ArithmeticError`/`DivisionByZeroError`, `AssertionError`,
    `UnhandledMatchError` — usually caused by programming mistakes. Since PHP 7, most
    fatal errors are thrown as `Error` objects instead of terminating the script.

    `Exception` is the base for application-level and library exceptions, including
    SPL subclasses such as `RuntimeException`, `LogicException`,
    `InvalidArgumentException`, and `PDOException`.

    `Error` does not extend `Exception`, so `catch (Exception $e)` does not catch
    `Error`s. Catch `Throwable` (or `catch (Error|Exception $e)`) to catch both.
- id: php-error-02
  answer: |-
    `finally` runs after the `try` and any matching `catch`, whether or not an
    exception was thrown or caught, and even when `try`/`catch` uses `return`,
    `break`, `continue`, or `goto`. It is the right place for cleanup (closing handles,
    releasing locks) and runs before control leaves the `try` statement. `exit`/`die`
    inside `try` or `catch` skips `finally`.

    If both `try`/`catch` and `finally` contain a `return`, the `finally` `return`
    wins and overrides the earlier return value; it also suppresses an uncaught
    exception in flight. Throwing from `finally` similarly replaces the original
    exception. For that reason, returning or throwing from `finally` is discouraged.
- id: php-error-03
  answer: |-
    Define a custom exception by extending `Exception` or a more specific SPL class
    (usually `RuntimeException` or `InvalidArgumentException`), optionally adding
    fields or a constructor:

    `class UserLoadException extends RuntimeException {}`

    Chain the lower-level exception by passing it as the third argument (`$previous`):
    `catch (PDOException $e) { throw new UserLoadException("Cannot load user $id", 0, $e); }`
    (or `previous: $e`). PHP also sets `$previous` automatically when a new exception
    is thrown inside a `catch` block.

    Chaining preserves the original exception's class, message, code, and stack trace,
    retrievable via `$e->getPrevious()`. Upper layers can translate low-level failures
    into domain-meaningful exceptions without losing the root cause needed for
    logging and debugging.
- id: php-error-04
  answer: |-
    `try`/`catch` handles thrown `Throwable` objects. `set_error_handler()` registers a
    callback for traditional PHP diagnostic errors — `E_WARNING`, `E_NOTICE`,
    `E_DEPRECATED`, user errors from `trigger_error()`, etc. — which are not exceptions
    and are never caught by `catch`. (True `E_ERROR` fatals cannot be handled this way.)

    To make warnings catchable, install a handler that converts them to `ErrorException`:

    ```
    set_error_handler(function (int $severity, string $message, string $file, int $line): bool {
        if (!(error_reporting() & $severity)) {
            return false; // respect @ suppression
        }
        throw new ErrorException($message, 0, $severity, $file, $line);
    });
    try { $fp = fopen('/no/such/file', 'r'); }
    catch (ErrorException $e) { /* handle */ }
    ```

    Use `restore_error_handler()` to revert, and remember to check `error_reporting()`
    so `@`-suppressed calls do not throw.
- id: php-arrays-01
  answer: |-
    PHP has one `array` type: an ordered map (hash table) of key → value pairs that
    preserves insertion order and supports `int` and `string` keys.

    A "list" is an array whose keys are consecutive integers starting from 0 in order
    (`[10, 20, 30]`); an "associative array" maps string (or non-sequential integer)
    keys to values (`['name' => 'Ada', 'age' => 36]`). Internally there is no separate
    type or structure: both are the same ordered hash table, including mixed keys.
    `array_is_list()` (PHP 8.1) tests the list property, and `json_encode()` uses it to
    decide between a JSON array and a JSON object.
- id: php-arrays-02
  answer: |-
    The spread operator `...` unpacks an array (or Traversable) into an array literal
    or a function call: `[...$a, ...$b]` or `foo(...$args)`. Since PHP 8.1, unpacking
    arrays with string keys in array literals is allowed: integer keys are renumbered
    sequentially from 0 (like `array_merge`), while duplicate string keys are
    overwritten by later arrays. Before 8.1, string keys threw an error. In argument
    unpacking, string keys become named arguments (PHP 8.0).

    Array destructuring assigns elements in order with `[$first, $second] = $arr;` or
    `list($first, $second) = $arr;`; missing slots can be skipped (`[, $second]`), and
    nesting is supported. Since PHP 7.1, destructuring can be keyed: `['id' => $id,
    'name' => $name] = $user;` (also `list('id' => $id, ...)`), which reads the named
    keys regardless of order and works with arrays implementing `ArrayAccess`. Keys in
    destructuring can be `int` or `string`; PHP does not support a JS-style `...$rest`
    catch-all element inside destructuring.
- id: php-arrays-03
  answer: |-
    PHP arrays are value types using copy-on-write (COW). `$b = $a;` and passing `$a`
    to a function by value do not duplicate the hash table: PHP copies the zval and
    increments the refcount. Only when one of the variables is modified does PHP
    "separate" (physically copy) the array so the other keeps its original contents.
    This gives value semantics cheaply.

    With references (`$b = &$a;` or `function f(array &$a)`), the zval becomes a
    reference wrapper shared by both names, so writes through either name are
    visible through the other and COW separation does not occur between them.
    References are therefore mutable aliases and can have subtle interactions with
    COW when mixed with normal values. Objects behave differently again: assignment
    copies an object handle, so both variables point to the same mutable object.
- id: php-arrays-04
  answer: |-
    Array keys can only be `int` or `string`; other types are coerced as follows:
    - `"1"` → integer `1` (canonical decimal integer strings, no leading `+` or
      leading zeros, within int range, are converted to int).
    - `1.9` → integer `1` (floats are truncated toward zero, so `-1.9` → `-1`).
    - `true` → integer `1` (`false` → `0`).
    - `null` → empty string `""`.

    Consequently `"1"`, `1.9`, and `true` all map to key `1` and collide with each
    other; `null` collides with `""`, and `false` with `0` and `"0"`. Non-canonical
    strings such as `"01"`, `"1.5"`, or `"abc"` remain strings.
- id: php-null-01
  answer: |-
    `??` (null coalescing) yields its left operand if it is set and not `null`,
    otherwise its right operand. It suppresses notices for undefined variables or
    array keys (it uses `isset`-like semantics) and only falls back on `null`: `0`,
    `false`, `""`, and `[]` are kept. It is right-associative, so `$a ?? $b ?? 'x'` works.

    `?:` (short ternary) yields its left operand if it is truthy, otherwise the right
    operand, so `0`, `""`, `"0"`, `false`, `[]`, and `null` all trigger the fallback.
    It does check that the left operand exists and emits an undefined variable/key
    warning if it does not.

    Example: with `$x = 0`, `$x ?? 'default'` returns `0`, while `$x ?: 'default'`
    returns `'default'`.
- id: php-null-02
  answer: |-
    `?->` (nullsafe operator, PHP 8.0) short-circuits a member-access chain: if the
    left operand is `null`, the whole chain evaluates to `null` instead of throwing an
    "attempt to read property/method on null" error.

    "Short-circuiting" means the remaining calls and property fetches in that chain
    are not evaluated at all. In `$a?->b()->c`, if `$a` is `null`, neither `b()` nor
    `->c` executes and the expression is `null`; if `$a` is an object, the normal chain
    `$a->b()->c` runs. Likewise in `$user?->getAddress()?->city()`, a null `$user` or
    a null address stops evaluation at that `?->`, skipping later calls (and their
    side effects). To guard the result of `b()`, place `?->` after it: `$a->b()?->c`.
- id: php-null-03
  answer: |-
    `$x ??= $y` assigns `$y` to `$x` only when `$x` is `null` or undefined; otherwise
    it leaves `$x` untouched and does not even evaluate `$y` (short-circuiting). It
    works on variables, array elements, and object properties and is right-associative.

    It is essentially shorthand for `$x = $x ?? $y`, but with practical differences:
    it does not emit an "undefined variable" notice when `$x` is unset, it evaluates
    a complex left-hand side only once (e.g. `$arr[computeKey()] ??= value()` calls
    `computeKey()` once rather than twice), and it performs no assignment at all when
    `$x` is non-null (relevant for magic `__set` or references). Like `??`, it checks
    only `null`, not other falsy values.
- id: php-null-04
  answer: |-
    `isset($x)` is `true` if `$x` exists and is not `null`; it returns `false` for
    undefined or `null`, without a notice.

    `empty($x)` is `true` if `$x` does not exist or is falsy: `null`, `false`, `0`,
    `0.0`, `""`, `"0"`, or `[]`; it also never emits a notice.

    `$x === null` checks strictly for `null` only, and emits an "Undefined variable"
    warning if `$x` does not exist.

    They disagree for any set-but-falsy value: with `$x = 0` (or `""`, `false`, `[]`),
    `isset($x)` is `true` while `empty($x)` is also `true` — so `empty()` is not the
    negation of `isset()`. For an undefined `$x`, `isset($x)` is `false` and
    `empty($x)` is `true`, whereas `$x === null` warns.
- id: php-match-01
  answer: |-
    `match` (PHP 8.0) is an expression: it produces a value usable in assignments,
    returns, or argument lists, and its arms are single expressions (including
    `throw`), not statement blocks. Multiple values can share an arm with commas, and
    `default` handles anything else.

    Key differences from `switch`:
    - Comparison: `match` uses strict `===` (no type juggling); `switch` uses loose `==`.
    - Fallthrough: `match` has no implicit fallthrough and needs no `break`; `switch`
      falls through to subsequent cases unless terminated.
    - Nature: `match` is an expression and evaluates its subject once; `switch` is a
      control-flow statement that can contain multi-statement cases.
    - Unmatched values: `match` throws `UnhandledMatchError` if nothing matches and
      there is no `default`; `switch` simply does nothing.
- id: php-match-02
  answer: |-
    Because `match` compares with `===`, values that `switch` would consider equal
    under `==` fail to match. Matching `0` is the classic case: `match (0)` does not
    match `'0'`, `false`, `0.0`, `""`, `null`, or `[]`, whereas `switch (0)` matches
    `case '0':` and `case false:` (and in PHP 7, even `case 'foo':`). Likewise
    `match (1)` does not match `1.0` (int vs float), and `match ('1')` does not match `1`.

    In practice, untrusted input from `$_GET`/`$_POST`, PDO, or CSV often arrives as
    strings: `match ($_POST['choice']) { 0 => 'no', 1 => 'yes' }` will throw
    `UnhandledMatchError` for `"0"` or `"1"`. Cast the input first or match string
    cases explicitly. `match (true)` arms must also evaluate to actual `bool`, not
    merely truthy values, for the same strict reason.
- id: php-match-03
  answer: |-
    `switch` is still preferable when you rely on loose comparison (for example,
    numeric strings from HTTP requests or databases that you want to match int cases),
    when each branch needs multiple statements or complex control flow without
    wrapping it in a helper function, when intentional fallthrough between cases is
    desired, or when you want to perform side effects and ignore unmatched values
    without throwing an exception. It is also the only option on PHP < 8.0.

    `match` wins when mapping an input to a value with strict, fallthrough-free logic.
- id: php-match-04
  answer: |-
    Use the boolean literal `true` as the match subject and put conditions in the arms:

    ```
    $label = match (true) {
        $score >= 90 => 'A',
        $score >= 80 => 'B',
        $score >= 70 => 'C',
        default      => 'F',
    };
    ```

    This works because `match` evaluates each arm expression in order and compares it
    to the subject using `===`: the first condition that evaluates strictly to `true`
    wins, exactly like the first satisfied `if`/`elseif` branch. It short-circuits,
    returns a value, has no fallthrough bugs, and throws `UnhandledMatchError` if no
    condition is true (so add `default` unless that error is desired). Conditions must
    be boolean expressions, not arbitrary truthy values, because `true === 1` is false;
    add `default` or explicit comparisons for non-boolean results.
