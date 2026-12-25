- id: vbnet-syntax-01
  answer: |-
    Declare a variable with `Dim name As Type [= initialValue]`, e.g. `Dim count As Integer = 0`.
    With `Option Infer On`, `Dim count = 0` infers `Integer`; declare several with `Dim a As Integer, b As String`.
    Statements end at the line break, so no terminator is needed; use `:` to put multiple statements on one line.
    Continue a statement with a trailing space and underscore (` _`) at the end of the line, e.g. `Dim x = 1 + _` then next line `2`.
    VB 10+ also continues implicitly after commas, opening parentheses, and binary operators.
- id: vbnet-syntax-02
  answer: |-
    `Option Explicit On` requires every variable to be declared before use; `Off` permits implicit (untyped/Object) declarations.
    `Option Strict On` forbids implicit narrowing conversions and late binding through `Object`, requiring explicit `CType`/`DirectCast`/`CInt` etc.
    `Option Infer On` lets the compiler infer local variable types from their initializers; with `Off`, `Dim x = 5` becomes `Object`.
    `Option Strict On` matters because it turns silent data loss and late-bound runtime errors into compile-time errors, and avoids late-binding overhead.
- id: vbnet-syntax-03
  answer: |-
    A `Module` is a container whose members are implicitly `Shared` (static): you never instantiate it and access members as `ModuleName.Member`.
    A `Module` cannot be inherited from, cannot inherit a base class, and cannot implement interfaces.
    A `Class` is a reference type instantiated with `New`, supports instance state and constructors, and participates in single inheritance and interface implementation.
    Use `Module` for stateless utility methods or genuinely global shared data; use `Class` for objects with identity and per-instance state.
- id: vbnet-syntax-04
  answer: |-
    A `Sub` performs work and returns no value; a `Function` returns a value and declares a return type with `As T`.
    A `Function` returns via `Return expression` or by assigning to its own name (`MyFunc = expression`) and can be used in expressions; a `Sub` cannot.
    Example: `Function Add(a As Integer, b As Integer) As Integer` / `Return a + b` / `End Function`.
- id: vbnet-props-01
  answer: |-
    An auto-implemented property is declared without `Get`/`Set` bodies, e.g. `Public Property Name As String`.
    The compiler generates a hidden backing field and trivial get/set accessors automatically.
    A full property declares its own backing field and explicit `Get`/`Set` blocks, allowing validation, computation, lazy initialization, or change notifications.
    Auto-properties also cannot give `Get` and `Set` different accessibility levels; a full property is required for that.
- id: vbnet-props-02
  answer: |-
    The compiler names the backing field `_PropertyName`, e.g. `_Name` for `Property Name`.
    Initialize an auto-property with a property initializer: `Public Property Name As String = "unknown"`.
    Alternatively, assign it in the class constructor (required for `ReadOnly` auto-properties).
- id: vbnet-props-03
  answer: |-
    Use `Public ReadOnly Property X As Integer` for get-only access and `Public WriteOnly Property X As Integer` for set-only access, or omit the corresponding accessor in a full property.
    Yes, an auto-implemented property can be `ReadOnly`: `Public ReadOnly Property Id As Integer = 1`, or assigned in the constructor.
    A `WriteOnly` auto-property is not supported/meaningful; use a full property with only a `Set` block.
- id: vbnet-props-04
  answer: |-
    A default property, marked `Default`, lets you use `obj(index)` instead of `obj.Item(index)`, like an indexer.
    It must take at least one parameter (index argument) and must be an instance member, not `Shared`.
    It is conventionally named `Item`, and you can overload it with different parameter lists.
- id: vbnet-null-01
  answer: |-
    `Nothing` represents the default (zero-initialized) value of whatever type the context requires.
    For a reference type, `Nothing` is a null reference pointing to no object.
    For a value type, `Nothing` is the default value, e.g. `0` for `Integer`, `False` for `Boolean`, not a null reference.
    For `Nullable(Of T)`, `Nothing` means `HasValue = False`.
- id: vbnet-null-02
  answer: |-
    Declare it as `Dim n As Nullable(Of Integer)` (VB has no `?` shorthand) and optionally assign `= Nothing` or `= 42`.
    Check `If n.HasValue Then` and read `n.Value` only when `HasValue` is `True`; reading `.Value` when empty throws `InvalidOperationException`.
    Convenient safe forms: `n.GetValueOrDefault()`, `If(n, defaultValue)`, or `If n Is Nothing Then`.
- id: vbnet-null-03
  answer: |-
    `If(a, b)` is the null-coalescing form: it returns `a` unless `a` is `Nothing`, then `b`.
    `If(condition, a, b)` is the short-circuiting conditional operator: only the selected branch is evaluated.
    `IIf(condition, a, b)` is an old function that evaluates all arguments eagerly and returns `Object`.
    `If` is preferred because it short-circuits (avoiding null dereferences in the unselected branch), is strongly typed, and avoids boxing; `IIf` can throw from the branch that should not run.
- id: vbnet-null-04
  answer: |-
    `Is` and `IsNot` test reference identity directly and never invoke an overloaded `=` operator.
    `= Nothing` calls the type's equality operator (or value comparison), which may be overloaded or behave differently from a null check, and may not even compile for some reference types under `Option Strict On`.
    On value types, `= Nothing` compares against the default value rather than testing for null, so `Is Nothing` is the correct reference null test.
- id: vbnet-errors-01
  answer: |-
    Structure: `Try` (guarded code), one or more `Catch [ex As ExceptionType] [When cond]` blocks, optional `Finally`, then `End Try`; at least one `Catch` or `Finally` is required.
    Catch blocks are checked in order when an exception occurs in `Try`.
    `Finally` always runs when control leaves the `Try` block, whether an exception occurred or not, including after `Return` or `GoTo` inside `Try`/`Catch`, barring abrupt process termination.
    Use it for guaranteed cleanup, or prefer `Using` for `IDisposable` resources.
- id: vbnet-errors-02
  answer: |-
    `Catch ex As MyException When ex.Code = 42` attaches a boolean filter evaluated before the handler is entered; if `False`, the exception skips this handler and continues searching.
    This avoids catching exceptions you cannot handle and then rethrowing them, so the original exception and stack trace propagate cleanly to an outer handler.
    .NET evaluates filters before unwinding inner stack frames and their `Finally` blocks, which also helps diagnostics.
    It reduces nested `Try` blocks and avoids the `Throw ex` stack-trace pitfall.
- id: vbnet-errors-03
  answer: |-
    Bare `Throw` inside a `Catch` rethrows the current exception while preserving its original stack trace.
    `Throw ex` throws the caught object as a new exception, resetting the stack trace to this rethrow point and losing the original origin.
    Use bare `Throw` to rethrow; to add context, throw a new exception passing `ex` as the `InnerException`.
- id: vbnet-errors-04
  answer: |-
    Legacy handling uses `On Error GoTo label`, `On Error Resume Next`, `On Error GoTo 0`, `Err.Number`/`Err.Description`, `Err.Raise`, `Err.Clear`, and `Resume` (VB6/VBA style).
    It relies on labels and a global `Err` object, can silently swallow errors, has no typed exceptions or filters, and makes reliable cleanup awkward.
    Structured `Try/Catch/Finally` gives scoped, typed handlers, exception filters, preserved stack traces, and guaranteed cleanup, so it is preferred in modern VB.NET.
- id: vbnet-linq-01
  answer: |-
    ```vb
    Dim query = From item In products
                Where item.Price > 10
                Select item.Name, item.Price
    ```
    Keywords: `From ... In` defines the source and range variable, `Where` filters, `Select` projects (multiple expressions yield an anonymous type).
    Related clauses include `Order By`, `Let`, `Distinct`, `Take`, `Skip`, and `Into`.
- id: vbnet-linq-02
  answer: |-
    ```vb
    Dim summary = From o In orders
                  Group By o.CustomerId Into Total = Sum(o.Amount), OrderCount = Count()
    ```
    Use `Group By keyExpression Into ...` (or `Group rows By keyExpression Into Group, ...`).
    `Into` names the group (`Group`) and/or applies aggregate functions such as `Count`, `Sum`, `Min`, `Max`, `Average`, or `Aggregate`.
    Each result carries the group key plus the computed aggregate values.
- id: vbnet-linq-03
  answer: |-
    `Aggregate` is a VB query clause that reduces elements to a single result using aggregate functions, e.g. `Dim total = Aggregate n In numbers Into Sum(n)`.
    `From` starts a query over a source and produces a sequence of elements (deferred `IEnumerable`).
    `Aggregate ... Into` collapses the sequence into one scalar or an anonymous object of aggregate results and enumerates the source immediately rather than returning a lazy sequence.
- id: vbnet-linq-04
  answer: |-
    Deferred (lazy) execution means a query expression only builds a query definition; the source is not enumerated until the result is iterated.
    Force immediate execution with `query.ToList()`, `ToArray()`, `ToDictionary()`, or a `For Each` loop; terminal operators like `Count()`, `First()`, `Sum()`, and the `Aggregate` clause also enumerate right away.
    `ToList()`/`ToArray()` snapshot the results, avoiding surprises if the source or captured variables change before iteration.
- id: vbnet-events-01
  answer: |-
    `Private WithEvents _btn As Button` declares a field whose events the compiler allows this class to handle declaratively.
    A handler declares `Handles _btn.Click`:
    ```vb
    Private Sub Btn_Click(sender As Object, e As EventArgs) Handles _btn.Click
    End Sub
    ```
    VB wires the handler automatically when an object is assigned to the `WithEvents` field and unwires/re-wires on reassignment.
    A handler signature must match the event delegate; `Handles` can list multiple comma-separated events, and `WithEvents` applies to member fields, not local variables.
- id: vbnet-events-02
  answer: |-
    `AddHandler obj.Click, AddressOf ClickHandler` attaches a delegate to an event at runtime; `RemoveHandler obj.Click, AddressOf ClickHandler` detaches it.
    `AddressOf` produces the delegate instance pointing to the method required by the event's delegate type.
    Use them when the source is a local variable, created dynamically (loops/arrays of controls), subscribed conditionally, is a `Shared` event, or needs explicit unsubscription to prevent memory leaks.
- id: vbnet-events-03
  answer: |-
    Standard event: `Public Event ThresholdReached As EventHandler(Of ThresholdArgs)`, raised with `RaiseEvent ThresholdReached(Me, New ThresholdArgs(value))`.
    Handlers receive `sender` (typically `Me`, the raiser) and an `EventArgs`-derived object carrying event data.
    A `Custom Event` gives explicit control:
    ```vb
    Public Custom Event Changed As EventHandler
        Private _handlers As EventHandler
        AddHandler(value As EventHandler)
            _handlers = CType(Delegate.Combine(_handlers, value), EventHandler)
        End AddHandler
        RemoveHandler(value As EventHandler)
            _handlers = CType(Delegate.Remove(_handlers, value), EventHandler)
        End RemoveHandler
        RaiseEvent(sender As Object, e As EventArgs)
            If _handlers IsNot Nothing Then _handlers(sender, e)
        End RaiseEvent
    End Event
    ```
- id: vbnet-events-04
  answer: |-
    Choose `WithEvents`/`Handles` for design-time-known objects with lifetimes tied to the containing object, such as form controls; it is concise and auto-wires on reassignment.
    Choose `AddHandler`/`RemoveHandler` for dynamic or local event sources, collections, conditional subscriptions, shared events, or lambda handlers.
    Dynamic subscription also requires explicit `RemoveHandler` to avoid keeping objects alive through event references.
- id: vbnet-oop-01
  answer: |-
    `Inherits` derives a class from a base class, reusing its implementation and allowing overrides of `Overridable`/`MustOverride` members: `Class Dog : Inherits Animal`.
    `Implements` fulfills an interface contract, either with `Class Dog : Implements IAnimal` or per-member `Implements IAnimal.Speak`.
    A class can have at most one `Inherits` base class (single inheritance) but can implement any number of interfaces.
- id: vbnet-oop-02
  answer: |-
    `MustInherit` marks an abstract class that cannot be instantiated directly and may contain `MustOverride` members.
    `MustOverride` declares an abstract member with no implementation; every concrete derived class must supply an `Overrides` implementation.
    `Overridable` allows a derived class to replace a base implementation; `Overrides` performs that replacement.
    `NotOverridable` prevents further overriding in derived classes (an `Overrides` member can be sealed this way; `NotInheritable` seals the class itself).
- id: vbnet-oop-03
  answer: |-
    `Shared` marks a static member belonging to the type itself: one copy exists for all instances, and it cannot access `Me` or instance members.
    An instance member has separate state per object and requires an instance.
    Access a shared member through the type name, e.g. `Math.Abs(-1)` or `MyClass.SharedMethod()`, without creating an instance.
- id: vbnet-oop-04
  answer: |-
    `Me` refers to the current instance and uses virtual dispatch, so calling an `Overridable` member through `Me` invokes the most-derived override.
    `MyBase` refers to the base-class portion of the current instance, letting you call the base implementation of an overridden member.
    `MyClass` refers to the current instance with non-virtual dispatch: calls to `Overridable` members always resolve to this class's own implementation.
    `MyClass` differs from `Me` when a base method calls an `Overridable` method overridden in a derived class: `Me.Work()` runs the derived override, `MyClass.Work()` runs the base version.
- id: vbnet-convarr-01
  answer: |-
    `CType(expr, T)` performs any legal conversion, including built-in numeric/string conversions, boxing, downcasts, and user-defined conversion operators.
    `DirectCast(expr, T)` requires identity or an inheritance/interface relationship; it does no value conversion or user-defined operator, is faster, and throws `InvalidCastException` on failure.
    `TryCast(expr, T)` has `DirectCast`'s restrictions (reference/nullable types) but returns `Nothing` instead of throwing when the cast fails.
    Use `CType` for general conversions, `DirectCast` when the runtime type relationship is known, and `TryCast` followed by `IsNot Nothing` when failure is expected.
- id: vbnet-convarr-02
  answer: |-
    A widening conversion always succeeds without data loss, e.g. `Integer` to `Long`, `Integer` to `Double`, or derived class to base class.
    A narrowing conversion can lose precision or fail at runtime, e.g. `Double` to `Integer`, `Long` to `Integer`, or base to derived.
    `Option Strict On` allows implicit widening but rejects implicit narrowing (and late binding), requiring an explicit conversion such as `CInt`, `CType`, or `DirectCast`.
- id: vbnet-convarr-03
  answer: |-
    Yes, VB arrays are 0-based by default; you can specify other bounds with `Dim a(1 To 10) As Integer`.
    In `Dim a(n) As Integer`, `n` is the upper bound (maximum index), so the array has `n + 1` elements with indices `0` through `n`.
    Use `ReDim Preserve a(newUpperBound)` to resize while keeping contents; plain `ReDim` discards existing elements.
    `ReDim Preserve` cannot change the number of dimensions, and for multidimensional arrays only the last dimension's bound may change; `Array.Resize` is another option.
- id: vbnet-convarr-04
  answer: |-
    `CInt`, `CStr`, `CDbl` are built-in VB conversion functions that explicitly convert to `Integer`, `String`, and `Double` (with rounding/overflow checks and culture-aware string conversions); siblings include `CLng`, `CDec`, `CBool`, `CDate`.
    `&` is the string concatenation operator and coerces both operands to strings.
    `+` is overloaded for numeric addition and string concatenation, so with mixed types it can add numbers or fail with an invalid cast under `Option Strict On`.
    Always use `&` for string concatenation to avoid that ambiguity.
