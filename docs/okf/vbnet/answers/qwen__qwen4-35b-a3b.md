# vbnet knowledge benchmark — answers
# Model: openrouter/qwen/qwen4-35b-a3b   (provider-stripped id: qwen/qwen4-35b-a3b)
# CLOSED-BOOK via ocode run, tools denied, empty scratch cwd. corpus_rev 1.

```yaml
- id: vbnet-syntax-01
  answer: |
    Declare a variable with Dim: `Dim x As Integer = 5` (Const for constants).
    Statements are not terminated by a semicolon — each statement ends at the end
    of the line. To continue one statement across lines, put a space followed by an
    underscore (` _`) at the end of the line. A statement can also be continued
    implicitly after a comma or an opening parenthesis/bracket, and a single-line
    comment can be continued with `_` as its last character.

- id: vbnet-syntax-02
  answer: |
    Option Explicit: requires every variable to be declared (Dim) before use —
    catches typos in variable names at compile time.
    Option Infer: lets the compiler infer a variable's type from its initializer,
    so `Dim x = 5` becomes Integer without writing `As Integer`.
    Option Strict: controls conversion checking. `Option Strict On` forbids implicit
    narrowing conversions and late binding; every conversion must be explicit
    (CType/DirectCast/TryCast) and types must match.
    Option Strict On matters because it moves type errors from runtime to compile
    time: no silent data loss (e.g. Double to Integer), no accidental late binding
    (which disables IntelliSense and is slower and error-prone), and better
    performance. It is the recommended default for new VB code.

- id: vbnet-syntax-03
  answer: |
    A Class is a normal type: it can be instantiated, can have instance and Shared
    members, and can be inherited from or inherited from other classes.
    A Module is effectively a static container: it cannot be instantiated, cannot be
    inherited (it is implicitly NotInheritable/sealed), and its members are implicitly
    Shared (static). Modules are used for entry points (`Sub Main`) and global
    utility code. You cannot declare instance members in a Module, and you cannot
    create instances of one with New.

- id: vbnet-syntax-04
  answer: |
    A Sub (procedure) does not return a value; a Function returns one.
    A Function returns its value by assigning to the function's own name inside the
    body (`Function Area(r As Double) As Double: Area = 3.14159 * r * r`), or by
    using a `Return expression` statement. `Return` also exits the function early.
    With Option Strict On, all code paths should assign a return value (or use
    Return), otherwise a compile error occurs for a non-Void function.

- id: vbnet-props-01
  answer: |
    An auto-implemented property declares just the property and its type, with no
    explicit Get/Set body: `Public Property Name As String`. The compiler generates
    a hidden private backing field and the accessor methods automatically.
    A full property has an explicit body with a private backing field you declare
    yourself:
    `Private _name As String` and `Public Property Name As String Get ... Set ...`.
    The difference is control: auto-properties are just get/set storage; full
    properties let you add validation, transformation, lazy computation, or logging
    in the accessors.

- id: vbnet-props-02
  answer: |
    The backing field is compiler-generated and is NOT accessible by name from VB
    source — you cannot reference it directly; you only use the property. (In IL it
    appears under a compiler-mangled name like `<Name>k__BackingField`, but VB code
    never names it.)
    Initialize an auto-property with an initializer at declaration (VB 14 / VS 2015+):
    `Public Property Name As String = "Untitled"` or `Public Property Age As Integer = 0`.

- id: vbnet-props-03
  answer: |
    Read-only: declare `ReadOnly Property P As T` with only a Get accessor (or an
    auto-property with an initializer). Write-only: declare `WriteOnly Property P As T`
    with only a Set accessor.
    Yes, an auto-implemented property can be ReadOnly, but only with an initializer:
    `Public ReadOnly Property MaxRetries As Integer = 3`. A get-only auto-property
    without an initializer is not allowed, since there would be nothing to store.

- id: vbnet-props-04
  answer: |
    A Default property is declared with the `Default` keyword and becomes the class's
    default member, so it can be used without naming it — e.g. `obj(index)` calls the
    default property's getter/setter, and passing the object where the default member
    is expected binds to it. The classic example is the VB6 Collection's Items default
    property.
    Constraint: a class can have only one Default property. (It must be a property,
    not a field, and only one per class is allowed.)

- id: vbnet-null-01
  answer: |
    Nothing is VB's null literal.
    For a reference type, Nothing means the reference points to no object (null) —
    using it to access members throws a NullReferenceException.
    For a value type, Nothing means the zero-initialized value of that type: 0 for
    Integer, False for Boolean, a struct with all fields zeroed. It does NOT mean
    "no value" for value types — that is what Nullable(Of T) is for.

- id: vbnet-null-02
  answer: |
    Declare a nullable value type by appending `?`: `Dim x As Integer?` (or
    `Dim x As Nullable(Of Integer)`).
    Check with `x.HasValue` (or `x IsNot Nothing`), and read the value with `x.Value`
    — which throws InvalidOperationException if there is no value. Safe alternatives:
    `x.GetValueOrDefault()` returns the value or the type's default, and
    `If(x.HasValue, x.Value, defaultValue)` avoids the throw.

- id: vbnet-null-03
  answer: |
    `If(a, b)` is the VB conditional/null-coalescing operator: `If(cond, truePart,
    falsePart)` evaluates cond and returns one branch, and `If(expr1, expr2)` returns
    expr2 if expr1 is Nothing. It is short-circuiting — only the chosen branch is
    evaluated — and preserves the operand types.
    `IIf(a, b, c)` is a legacy runtime function. It always evaluates all three
    arguments (no short-circuiting), and returns Object, which boxes value types and
    can cause conversion errors. If is preferred because it is efficient, type-safe,
    and safe for null-coalescing.

- id: vbnet-null-04
  answer: |
    `Is` / `IsNot` are VB's reference-identity operators: they compare whether two
    references point to the same object (or whether one is Nothing) without invoking
    any code. `=` invokes the type's equality operator, which may be overloaded and
    may throw, have side effects, or custom semantics — so it is unreliable for a pure
    null test. Also, `= Nothing` does not even compile for a value type, because
    Nothing is not a value of that type. Use `Is Nothing` / `IsNot Nothing`.

- id: vbnet-errors-01
  answer: |
    `Try` contains the code that might throw. Zero or more `Catch` blocks follow, each
    typed to an exception class (`Catch ex As IOException`); the runtime matches the
    thrown exception to the first compatible Catch, in order. `Finally` is optional and
    always runs last — whether the Try completed normally, an exception was caught, or
    an exception propagated — making it the right place for cleanup (close files,
    Dispose, release locks). You can also use `Exit Try` / `Exit Sub` inside.

- id: vbnet-errors-02
  answer: |
    `Catch ex As Exception When condition` attaches an exception filter: the `When`
    expression is evaluated at the moment the exception is thrown, before the handler
    runs. If the filter is False, that Catch is skipped and the exception goes to the
    next Catch or propagates.
    Use it instead of catching-then-rechecking because the filter runs while the
    exception's state is intact — the original stack trace and exception details are
    preserved, and the condition can inspect the exception (e.g. `When ex.ErrorCode = 5`)
    without entering the handler and losing that context.

- id: vbnet-errors-03
  answer: |
    A bare `Throw` rethrows the current exception, preserving its original stack trace
    and origin. `Throw ex` throws the same exception object but resets its stack trace
    to the current method, so the original throw site is lost from the trace.
    It matters for debugging: use bare `Throw` when rethrowing to keep the original
    stack trace; only use `Throw ex` when you intentionally want to re-raise at the
    current location (or wrap/modify it).

- id: vbnet-errors-04
  answer: |
    Legacy VB error handling uses `On Error Goto label` (jump to an error handler on
    error), `On Error Resume Next` (ignore errors and continue), and the `Err` object
    (`Err.Number`, `Err.Description`, `Err.Source`) to inspect the last error.
    Structured Try/Catch/Finally is preferred because it is scope-based (handlers apply
    only to the Try block), supports typed exception matching, guarantees cleanup via
    Finally, preserves stack traces, and integrates with .NET exceptions. On Error
    handling is unstructured, easy to leave enabled accidentally, slower, and gives no
    automatic cleanup.

- id: vbnet-linq-01
  answer: |
    A basic VB LINQ query expression:
        Dim results = From c In customers
                      Where c.Country = "USA"
                      Select c.Name
    Keywords involved: `From` (data source and range variable), `In`, `Where`
    (filter), and `Select` (projection). Other query keywords: `Order By`, `Group By`,
    `Join`, `Let`, `Distinct`, `Into`, `Skip`, `Take`. The whole expression can be
    followed by `Into` to continue processing the projection.

- id: vbnet-linq-02
  answer: |
    Use `Group By ... Into` to group elements, then aggregate each group in the
    `Into` clause:
        Dim q = From o In orders
                Group By o.CustomerId Into g = Group
                Select New With { .Id = g.Key, .Count = g.Count(),
                                  .Total = g.Sum(Function(x) x.Amount) }
    Here `g` is each group: `g.Key` is the grouping key, and `g.Count()`, `g.Sum(...)`,
    `g.Average(...)`, etc. aggregate the group's elements. The `Into g = Group` form
    names the grouped sequence so you can use it in the following clauses.

- id: vbnet-linq-03
  answer: |
    `Aggregate` is a VB query keyword that performs a reduction: it folds a sequence
    into a single accumulated value (e.g. a sum or product), rather than projecting
    individual elements.
    `From ... Select` produces a sequence whose elements come from the source;
    `Aggregate ... Into` produces one result value. Example shape:
        Dim total = From n In numbers Aggregate n Into result
    (sums the sequence), or with an explicit accumulator form such as
    `Aggregate n Into product = product * n` for a product.
    Note: I am confident on the semantics; the exact VB accumulator syntax details are
    the part I would double-check against the language reference.

- id: vbnet-linq-04
  answer: |
    Deferred (lazy) execution means a LINQ query is not run when it is defined — the
    iterator stores the query and only executes when it is enumerated (e.g. by a
    For Each loop, .ToList(), .First(), .Count(), or iterating the result). Changing
    the source after defining the query can change what the query sees.
    To force immediate execution in VB, enumerate or materialize it:
        Dim list = query.ToList()      ' or .ToArray()
    or call an executing operator such as `query.Count()`, `query.First()`, or loop
    with `For Each item In query`.

- id: vbnet-events-01
  answer: |
    `WithEvents` declares a variable (a field or local, usually an object like a
    control) whose events you want to handle in this class:
        Private WithEvents Button1 As Button
    `Handles` on a method subscribes that method to the event automatically, at object
    construction, with no explicit AddHandler call:
        Private Sub Button1_Click(sender As Object, e As EventArgs) _
            Handles Button1.Click
    The handler signature must match the event's delegate. WithEvents only works on
    fields/variables of an object type, and the Handles clause is how VB wires the
    subscription implicitly.

- id: vbnet-events-02
  answer: |
    `AddHandler` subscribes a delegate to an event at runtime; `RemoveHandler`
    unsubscribes it. `AddressOf` creates a delegate that points at a method:
        AddHandler Button1.Click, AddressOf Me.Button1_Click
        RemoveHandler Button1.Click, AddressOf Me.Button1_Click
    You must use them instead of `Handles` when: the event source is not known at
    compile time (e.g. an object passed in or created at runtime), you need to
    subscribe/unsubscribe dynamically, you need multiple or conditional handlers, or
    you need to unsubscribe (Handles subscriptions last for the object's lifetime and
    cannot be removed programmatically).

- id: vbnet-events-03
  answer: |
    Declare a custom event with the Event keyword and a delegate signature (built-in
    or custom):
        Public Event Clicked(ByVal sender As Object, ByVal e As EventArgs)
    Raise it with RaiseEvent, passing arguments matching the delegate:
        RaiseEvent Clicked(Me, EventArgs.Empty)
    Handlers are methods with a matching signature — typically
    `Public Sub Handler(sender As Object, e As EventArgs)` — subscribed via
    Handles, AddHandler, or (for a class's own event) by the consumer. Custom events
    can carry any argument list you define via a custom Delegate.

- id: vbnet-events-04
  answer: |
    Use WithEvents/Handles when the event source is known at compile time, the wiring
    is static, and you want automatic, lifetime-bound subscription with no cleanup code
    — this is the simple, common case (e.g. UI controls in a form).
    Use AddHandler/RemoveHandler when subscription is dynamic or at runtime: sources
    created later, objects passed into the class, multiple or conditional handlers,
    needing to unsubscribe (e.g. to avoid leaks or stop handling), or wiring events in
    a class library where the consumer controls the source. Also use AddHandler when
    the same method must handle several similar events.

- id: vbnet-oop-01
  answer: |
    `Inherits` specifies the base class a class derives from (single inheritance) —
    the base is usually MustInherit or a normal class. `Implements` specifies the
    interfaces the class implements:
        Public Class Customer Inherits Person Implements ICustomer
    A class can have at most ONE Inherits clause (one base class), but can list
    MULTIPLE interfaces in Implements, separated by commas.

- id: vbnet-oop-02
  answer: |
    Overridable: marks a member that derived classes may override (must be used on the
    base member).
    Overrides: in a derived class, provides the replacement implementation of an
    Overridable base member.
    MustOverride: declares an abstract member with no body; it must be overridden in
    any non-MustInherit derived class (the base class must be MustInherit or abstract).
    MustInherit: marks a class that cannot be instantiated directly — it exists to be
    derived from; it can (and often does) contain MustOverride members.
    NotOverridable: explicitly marks a member that cannot be overridden further (the
    default in VB unless Overridable is specified); also used to seal an Overrides
    implementation so it cannot be overridden again.

- id: vbnet-oop-03
  answer: |
    Shared means the member belongs to the type itself, not to any instance — there is
    one copy, shared by all objects, and it can be called without creating an object.
    An instance member belongs to each object and requires an instance reference.
    Access a shared member with the type name: `ClassName.MemberName` (e.g.
    `Math.Sqrt(4)`), or directly inside the class by name. Inside a Shared member you
    cannot reference instance members or `Me`, because there is no instance.

- id: vbnet-oop-04
  answer: |
    Me: the current instance of the class — the object the method is running on.
    MyBase: the base-class part of the current instance — used to call base members
    (e.g. `MyBase.ToString()`), access base fields/properties, or invoke a base
    constructor.
    MyClass: also the current instance, but it forces early (non-virtual) binding —
    it calls the implementation defined in the current class, bypassing any override
    in a derived class.
    MyClass differs from Me when a method is Overridable and overridden in a derived
    class: calling it via `Me.Method()` runs the derived override; calling it via
    `MyClass.Method()` runs the version declared in the current class. MyClass is also
    used to avoid infinite recursion when an override calls the base implementation,
    and to access members when late binding would otherwise apply.

- id: vbnet-convarr-01
  answer: |
    CType: performs a conversion using the language's conversion rules — it may call
    Convert (e.g. CInt/CStr semantics) or a user-defined conversion operator. Use it
    to convert between compatible value types and to String.
    DirectCast: a direct reference conversion — the object must already be (or derive
    from) the target type; otherwise it throws InvalidCastException. No conversion is
    attempted; it is like C#'s cast. Use it for casting between reference types.
    TryCast: like DirectCast but returns Nothing instead of throwing if the cast is
    not possible. Use it when the type might not match and you want to test safely.
    Under Option Strict On, DirectCast/TryCast are the correct tools for reference
    conversions; CType is for value conversions.

- id: vbnet-convarr-02
  answer: |
    A widening conversion goes from a smaller/lower-precision type to a larger one
    with no loss of information (e.g. Integer to Long, Integer to Double, Short to
    Integer). A narrowing conversion goes the other way and can lose data or precision
    (e.g. Double to Integer, Long to Integer, Decimal to Single).
    With Option Strict On: widening conversions are allowed implicitly; narrowing
    conversions are NOT allowed implicitly and require an explicit conversion
    (CType/DirectCast), forcing the programmer to acknowledge possible data loss.
    With Option Strict Off, narrowing conversions happen implicitly and can silently
    truncate or overflow.

- id: vbnet-convarr-03
  answer: |
    Yes — VB arrays are 0-based by default (LBound returns 0).
    `Dim a(n)` declares an array with upper bound n, i.e. n+1 elements (indices 0 to n)
    — the number in Dim is the upper bound, NOT the element count.
    To resize an array while keeping its contents, use `ReDim Preserve a(newUpperBound)`
    — Preserve copies the existing elements, but you may only change the upper bound of
    the LAST dimension. Plain `ReDim` resizes but clears the contents. For truly
    dynamic collections, use List(Of T) instead of arrays.

- id: vbnet-convarr-04
  answer: |
    CInt, CStr, and CDbl are the classic VB conversion functions: CInt converts a value
    to Integer (with rounding), CStr converts to String, CDbl converts to Double. They
    are explicit conversions and, under Option Strict, are how you convert between
    incompatible value types.
    Use `&` rather than `+` for string concatenation because `&` always treats both
    operands as strings and concatenates them. `+` is ambiguous: if both operands are
    numeric it performs addition, and if either operand is Nothing/Null the result can
    become Null or the operation can fail or behave unexpectedly. `&` is the safe,
    predictable concatenation operator.
```
