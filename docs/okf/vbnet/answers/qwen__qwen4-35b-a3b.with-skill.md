# vbnet — with-skill answers
# Model: openrouter/qwen/qwen4-35b-a3b, derived skill prepended, closed-book, tools denied.

```yaml
- id: vbnet-syntax-01
  answer: |
    Declare with `Dim` (or `Static`, `Private`, `Public`, `Protected` at member scope): `Dim x As Integer = 5`.
    A statement is terminated by a newline (line break); no semicolon is required. Multiple statements on one
    line are separated by a colon (`:`). To continue one logical statement across physical lines, put a space
    followed by an underscore (` _`) at the end of the line (line-continuation character); a trailing comment
    also ends the line. Blocks are closed with `End Sub`, `End Function`, `End Class`, etc.

- id: vbnet-syntax-02
  answer: |
    `Option Explicit On` requires every variable to be declared before use (no implicit/undeclared variables).
    `Option Strict On` disallows late binding and implicit narrowing conversions; all conversions must be
    explicit and types must be resolved at compile time. `Option Infer On` lets local variables infer their
    type from the initializer (`Dim x = 5` becomes `Integer`). `Option Strict On` matters because it catches
    type errors (e.g. implicit Double -> Integer narrowing, late-bound calls on `Object`) at compile time
    instead of producing silent data loss or runtime failures.

- id: vbnet-syntax-03
  answer: |
    A `Module` is a sealed class whose members are all `Shared`; it cannot be instantiated or inherited and is
    used for the program entry point (`Sub Main`) and global helper methods. A `Class` is a normal reference
    type that can be instantiated, inherited, and contain both instance and `Shared` members.

- id: vbnet-syntax-04
  answer: |
    A `Sub` is a procedure that does not return a value. A `Function` returns a value: declare its type with
    `As` (`Function Foo() As Integer`) and return it by assigning to the function name (`Foo = 42`) or by
    using `Return 42`.

- id: vbnet-props-01
  answer: |
    An auto-implemented property (`Public Property Name As String`) has the compiler generate a private
    backing field and default `Get`/`Set` accessors automatically — no explicit field or property body is
    written. A full property declares its own backing field and explicit `Get`/`Set` blocks, letting you add
    validation, lazy computation, or side effects in the accessors.

- id: vbnet-props-02
  answer: |
    The compiler-generated backing field is named `_Name` (leading underscore + property name), and it IS
    reachable by that name from inside the class. Give an auto-property a default with `= value` on the
    declaration: `Public Property Name As String = "unset"`.

- id: vbnet-props-03
  answer: |
    Read-only: declare only a `Get` accessor — `Public ReadOnly Property Name As String` (no `Set`). An
    auto-implemented property can be `ReadOnly`; it needs no initializer and its backing field can be assigned
    in the constructor or an initializer. Write-only: there is no auto `WriteOnly` property — write a full
    property with only a `Set` accessor (`Public WriteOnly Property P As Integer ... Set(value) ... End Set`).

- id: vbnet-props-04
  answer: |
    A default property is an indexer: `Default Public ReadOnly Property Item(i As Integer) As T` makes
    `obj(3)` shorthand for `obj.Item(3)`. Constraints: it must take at least one parameter (a parameterless
    property cannot be `Default`), and only one default property is allowed per type.

- id: vbnet-null-01
  answer: |
    `Nothing` is the default/unassigned value. For a reference type it is a null reference — the variable
    points at no object, and dereferencing it throws `NullReferenceException`. For a value type it is a
    zero-filled value (all fields set to their defaults), not a null reference; only `Nullable(Of T)` can be
    `Nothing`.

- id: vbnet-null-02
  answer: |
    Declare `Dim x As Integer?` (or `Nullable(Of Integer)`). Test with `x.HasValue` (or `x Is Nothing`, which
    also works for `Nullable`), and read via `x.Value` (or an implicit conversion). Reading `.Value` when the
    nullable is `Nothing` throws `InvalidOperationException`, so guard with `HasValue` first.

- id: vbnet-null-03
  answer: |
    `If(a, b)` is the conditional/null-coalescing operator: it returns `a` when `a` is not `Nothing`/`True`,
    otherwise `b`, and it short-circuits — `b` is evaluated only when needed. `IIf(a, b, c)` is a function that
    evaluates BOTH `b` and `c` before selecting, and returns `Object`, so it needs a cast. `If` is preferred
    because it short-circuits (avoiding side effects/exceptions in the unused branch) and is type-safe for
    null-coalescing.

- id: vbnet-null-04
  answer: |
    `Is` / `IsNot` are reference-comparison operators that test whether two references point to the same object
    (or whether a reference is null) directly. `= Nothing` would invoke the type's equality operator/overload,
    which may be custom, may throw, or may not exist, so `Is Nothing` is the correct, unambiguous null test.

- id: vbnet-errors-01
  answer: |
    `Try` contains the code that may throw; one or more `Catch ex As Type` blocks handle specific exception
    types (ordered most-derived first); `Finally` contains cleanup. The `Finally` block always runs — whether
    or not an exception was thrown, and even if the `Try`/`Catch` exits via `Return` or `Exit` — making it the
    place for releasing resources.

- id: vbnet-errors-02
  answer: |
    `Catch ex As Exception When condition` is an exception filter: the catch block is entered only when the
    filter expression evaluates to `True` (it can inspect `ex`); if `False`, the exception propagates (or the
    next `Catch` is tried). Use it instead of catching then re-checking/re-throwing inside the block to keep
    handlers clean and avoid re-throwing purely to skip handling.

- id: vbnet-errors-03
  answer: |
    A bare `Throw` rethrows the original exception, preserving its original stack trace. `Throw ex` re-raises
    the exception but resets the stack trace to the point of the rethrow, losing the original origin. Use bare
    `Throw` when you want the true failure location preserved for diagnostics.

- id: vbnet-errors-04
  answer: |
    Legacy VB6-style handling uses `On Error Goto Label` to jump to an error handler and `On Error Resume Next`
    to ignore errors, with the `Err` object (`Err.Number`, `Err.Description`, `Err.Clear`) describing the error.
    Structured `Try/Catch/Finally` is preferred because it gives typed exception handling, guaranteed `Finally`
    cleanup, preserved stack traces, no unstructured jumps, and works correctly with .NET exceptions.

- id: vbnet-linq-01
  answer: |
    ```vb
    Dim q = From c In customers
            Where c.City = "London"
            Select c.Name
    ```
    Keywords: `From`, `In`, `Where`, `Select` (plus `Group By`, `Join`, `Order By`, `Let`, `Into` for other
    shapes). Query expressions compile to extension-method (fluent) calls.

- id: vbnet-linq-02
  answer: |
    Use `Group By ... Into`:
    ```vb
    Dim q = From s In sales
            Group s By s.Region Into g = Group, count = Count()
            Select New With { .Region = g.Key, .Count = count }
    ```
    `Group <element> By <key> Into <name> = Group` yields groups whose `.Key` is the group key and `.Group` is
    the collection; aggregate functions (`Sum`, `Count`, `Avg`, `Max`, `Min`) can be added in the `Into` clause.

- id: vbnet-linq-03
  answer: |
    `Aggregate` reduces a sequence to a single value. Syntax: `Aggregate element In source Into result = expr`
    (an explicit seed can be supplied for operations like product). Unlike `From`, which projects/returns a
    sequence of elements, `Aggregate` returns one accumulated value. Example: `Dim total = Aggregate n In
    numbers Into total = total + n`.

- id: vbnet-linq-04
  answer: |
    Deferred (lazy) execution means the query is not run when written; it executes only when the result is
    enumerated. Force immediate execution by triggering enumeration — call `.ToList()`, `.ToArray()`,
    `.Count()`, `.First()`, `.Any()`, or iterate with `For Each`. `.ToList()` materializes the results.

- id: vbnet-events-01
  answer: |
    Declare a field `WithEvents` (only at class/module level — never a local variable and never a field of a
    `Structure`): `Private WithEvents btn As Button`. Then write a handler method with a `Handles` clause:
    `Private Sub Btn_Click(...) Handles btn.Click`. The compiler wires the handler automatically with no
    `AddHandler` call, and rewires it automatically if the `WithEvents` field is reassigned. One method can
    handle several events: `Handles btn1.Click, btn2.Click`.

- id: vbnet-events-02
  answer: |
    `AddHandler src.Evt, AddressOf Handler` attaches a handler; `RemoveHandler src.Evt, AddressOf Handler`
    detaches it (same arguments). `AddressOf` creates a delegate referencing the named method. You MUST use
    `AddHandler`/`RemoveHandler` (not `WithEvents`/`Handles`) in the hard cases: `Shared` events cannot be
    handled with `WithEvents`/`Handles`, and events raised by a `Structure` cannot use `WithEvents`. Runtime-
    created sources and dynamic attach/detach are also true reasons but incomplete without those two. Pair
    Add/Remove whenever the subscriber can be shorter-lived than the source, to avoid leaks.

- id: vbnet-events-03
  answer: |
    Declare on a class: `Public Event Clicked(ByVal sender As Object, ByVal e As EventArgs)`. Raise it with
    `RaiseEvent Clicked(Me, EventArgs.Empty)`. Handlers receive the declared arguments via a matching delegate
    signature, e.g. `Private Sub HandleClicked(sender As Object, e As EventArgs)`; custom event data derives
    from `EventArgs`.

- id: vbnet-events-04
  answer: |
    Choose `WithEvents`/`Handles` for declarative, compile-time wiring of known sources (forms/designer,
    static fields) where automatic rewiring on reassignment is useful. Choose `AddHandler`/`RemoveHandler`
    when the source is `Shared`, raised by a `Structure`, created at runtime, or when you need dynamic,
    conditional, or multiple handlers — and always pair `AddHandler` with `RemoveHandler` when the subscriber
    can outlive... i.e. be shorter-lived than the source, to detach and avoid leaks.

- id: vbnet-oop-01
  answer: |
    `Inherits` provides single-class inheritance: `Class Derived Inherits Base` — a class can have only ONE
    base class. `Implements` implements interfaces: `Class C Implements IFoo, IBar` — a class can implement
    MANY interfaces, providing implementations for their members (or inheriting them as `MustOverride`/
    `Overrides` from an abstract base).

- id: vbnet-oop-02
  answer: |
    `Overridable` marks a member as allowed to be overridden in a derived class. `Overrides` provides the
    overriding implementation (must match an `Overridable` or `MustOverride` base member). `MustOverride`
    declares an abstract member with no implementation, requiring a `MustInherit` (abstract) class.
    `MustInherit` marks a class that cannot be instantiated and is meant to be inherited. `NotOverridable`
    (the default) blocks further overriding — an `Overrides` member is sealed against further derivation.

- id: vbnet-oop-03
  answer: |
    `Shared` means the member belongs to the type itself, not to any instance — there is one copy per type and
    it can be called without creating an object. An instance member belongs to each object (one copy per
    instance) and requires an instance to call. Access a shared member via the type: `Type.Member` (e.g.
    `Math.Sqrt`) or `MyType.Member`; shared members cannot directly reference instance members.

- id: vbnet-oop-04
  answer: |
    `Me` refers to the current instance. `MyBase` refers to the base-class instance (to call base
    implementations of overridden members). `MyClass` refers to the current instance but forces a non-virtual
    (early-bound) call. `MyClass` differs from `Me` when a derived class overrides the member: `Me.Method()`
    invokes the derived override (virtual dispatch), while `MyClass.Method()` invokes the version defined in
    the current class, bypassing the override.

- id: vbnet-convarr-01
  answer: |
    `CType` performs a conversion using the conversion facilities/Convert class or defined conversion
    operators; it can change types (e.g. String <-> Integer) and respects `Option Strict`. `DirectCast` is a
    direct reference cast with no conversion — equivalent to C#'s `(Type)` — and throws
    `InvalidCastException` if the object is not actually that type; it is faster because no conversion is
    attempted. `TryCast` is like `DirectCast` but returns `Nothing` instead of throwing when the cast fails.
    Use `TryCast` when the type is uncertain, `DirectCast` when you know it, and `CType` for numeric/string
    conversions or when conversion operators exist.

- id: vbnet-convarr-02
  answer: |
    A widening conversion is implicit and lossless (e.g. `Integer` to `Long`, `Integer` to `Double`) and is
    allowed automatically even with `Option Strict On`. A narrowing conversion may lose data (e.g. `Double` to
    `Integer`, `Long` to `Integer`); with `Option Strict On` it is a compile-time error and requires an
    explicit conversion (`CType`, `CInt`, `Convert`). With `Option Strict Off`, implicit narrowing is allowed
    (VB6 behavior) and can silently lose data.

- id: vbnet-convarr-03
  answer: |
    Yes, VB arrays are 0-based by default (lower bound 0). `Dim a(n)` declares an array with indices `0` to
    `n`, i.e. `n + 1` elements (the bound is the UPPER bound). To resize while keeping contents, use
    `Array.Resize(a, newSize)` or `ReDim Preserve a(newSize)` for dynamic arrays — plain `ReDim` clears the
    contents, and `ReDim Preserve` can only change the last dimension.

- id: vbnet-convarr-04
  answer: |
    `CInt`, `CStr`, and `CDbl` convert a value to `Integer`, `String`, and `Double` respectively (using the
    Convert/conversion facilities). Use `&` for string concatenation because it forces string concatenation
    regardless of operand types (handling `Nothing` and numeric operands as strings), whereas `+` attempts
    arithmetic addition when both operands are numeric, causing type errors or unintended numeric addition.
    `&` is the safe, predictable concatenation operator in VB.
```
