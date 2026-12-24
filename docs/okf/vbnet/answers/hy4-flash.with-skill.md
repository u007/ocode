- id: vbnet-syntax-01
  answer: |-
    Declare a variable with `Dim name As Type [= initialValue]`, e.g. `Dim count As Integer = 0`. Multiple names in one `Dim` share the type unless each gets its own `As` clause (`Dim a, b As Integer` gives two Integers; `Dim a As Integer, b As String` gives different types). Local variables can omit `As Type` when `Option Infer On` allows inference from the initializer.

    Statements are terminated by the end of the line — no semicolon is needed. Use `:` to put several statements on one physical line (`x = 1 : y = 2`).

    Continue one statement across lines either implicitly (VB allows continuation after commas, opening parentheses/braces, binary operators, and certain keywords such as `From`, `Where`, `Select`, `AndAlso`) or explicitly with a trailing space and underscore:
    ```vb
    Dim total = a + _
                b + _
                c
    ```
    The `_` must be preceded by at least one space and be the last non-comment character on the line.
- id: vbnet-syntax-02
  answer: |-
    `Option Explicit On` (default) requires every variable to be declared with `Dim`/`Const`/etc. before use; with `Off`, undeclared names are created implicitly as `Object`.

    `Option Strict On` forbids implicit narrowing conversions, implicit late binding (calls on `Object`), and relaxed delegate/event conversions. All narrowing conversions must be explicit (`CType`, `DirectCast`, `TryCast`, conversion functions). `Option Strict Off` (default for new projects is On) permits implicit narrowing and late binding.

    `Option Infer On` lets the compiler infer the type of a local variable from its initializer (`Dim x = 42` → `Integer`) without violating `Option Explicit`. `Off` makes such a variable `Object` (when Strict is Off) or an error (when Strict is On).

    `Option Strict On` matters because it turns silent, dangerous runtime conversions and late-bound calls into compile-time errors: no unexpected `InvalidCastException`/`OverflowException`, no missed typos on `Object`, no late-binding performance penalty, and clearer, more maintainable code. Typical project header: `Option Strict On`, `Option Explicit On`, `Option Infer On`.
- id: vbnet-syntax-03
  answer: |-
    A `Module` is a static container: all its members are implicitly `Shared`, you cannot instantiate it with `New`, it cannot inherit from another class (nor be inherited from), and its members are accessible through the module name directly within its namespace (effectively a single shared set of members). Modules hold helper/utility procedures, constants, and shared state.

    A `Class` is a reference type that can be instantiated with `New`. Its members are instance members by default (unless marked `Shared`), each object has its own state, and classes support `Inherits`, `Implements`, overriding, and polymorphism.

    In short: `Module` = namespace-level shared members, no instances, no inheritance; `Class` = blueprint for objects, supports inheritance and per-instance state.
- id: vbnet-syntax-04
  answer: |-
    A `Sub` performs work and does not return a value; it is declared `Sub Name(args)` and exited early with `Exit Sub`. It can only be called as a statement.

    A `Function` computes and returns a value of a declared type: `Function Name(args) As ReturnType`. It returns via `Return expression` or by assigning to the function's own name (`Name = expression`, then `Exit Function`). It can be used in expressions, assignments, and conditions. If control reaches `End Function` without a return, the result is the default value of the return type (`Nothing`/0/`False`).
- id: vbnet-props-01
  answer: |-
    An auto-implemented property has no `Get`/`Set` body: `Public Property Name As String`. The compiler generates a hidden backing field and trivial accessors that just read/write it. It can also take an initializer (`Public Property Name As String = ""`).

    A full property declares explicit `Get` and/or `Set` blocks and usually a user-defined private backing field:
    ```vb
    Private _age As Integer
    Public Property Age As Integer
        Get
            Return _age
        End Get
        Set(value As Integer)
            If value < 0 Then Throw New ArgumentOutOfRangeException()
            _age = value
        End Set
    End Property
    ```
    Use a full property when you need validation, transformation, computed values, lazy initialization, change notification, logging, or different accessibility on Get vs Set. Auto-properties are for plain data storage.
- id: vbnet-props-02
  answer: |-
    The compiler-generated backing field is named `_<PropertyName>` — e.g. `Name` gets a private field `_Name` (this name is reserved; declaring your own `_Name` causes a conflict).

    Initialize an auto-property with a property initializer (VB 10+):
    ```vb
    Public Property Status As String = "new"
    Public ReadOnly Property Id As Integer = 42
    ```
    The initializer must be an expression that does not reference instance members such as `Me`; for instance-dependent defaults, assign the property in the constructor instead.
- id: vbnet-props-03
  answer: |-
    A read-only property has only a `Get` block:
    ```vb
    Public ReadOnly Property FullName As String
        Get
            Return _first & " " & _last
        End Get
    End Property
    ```
    A write-only property has only a `Set` block:
    ```vb
    Public WriteOnly Property Password As String
        Set(value As String)
            _hash = Hash(value)
        End Set
    End Property
    ```
    Yes, an auto-implemented property can be `ReadOnly`: `Public ReadOnly Property Id As Integer = 5`, or `Public ReadOnly Property Id As Integer` assigned only in the constructor. A `WriteOnly` auto-implemented property is not allowed — write-only properties need an explicit `Set` block.
- id: vbnet-props-04
  answer: |-
    A default property is marked with the `Default` keyword and can be accessed by supplying arguments directly after the object name, without naming the property — e.g. with `Default Public Property Item(index As Integer) As String`, you write `obj(0)` instead of `obj.Item(0)`. It is VB's form of an indexer.

    The essential constraint: a default property must take at least one parameter (an argument list), so `obj(args)` can be resolved. It is used on classes, structures, and interfaces to provide indexed access.
- id: vbnet-null-01
  answer: |-
    `Nothing` is the default (zero-initialized) value of a type, not a universal "null pointer".

    For reference types (`String`, classes, interfaces, arrays, delegates), `Nothing` is a null reference: the variable points to no object, and dereferencing it throws `NullReferenceException`.

    For value types (`Integer`, `Boolean`, `Double`, `DateTime`, structures, enums), `Nothing` means the type's default value — `0`, `False`, `0.0`, `DateTime.MinValue`, or a structure whose every field is set to its own default. So `Dim n As Integer = Nothing` yields `0`, not a null, and `n Is Nothing` is not valid for a non-nullable value type. Use `Nullable(Of T)` when you need a value type that can genuinely be "no value".
- id: vbnet-null-02
  answer: |-
    Declare it with `?` shorthand or `Nullable(Of T)` (where `T As Structure`):
    ```vb
    Dim age As Integer? = Nothing
    Dim score As Nullable(Of Double) = 98.5
    ```
    Check it with `age.HasValue`, or `age Is Nothing` / `age IsNot Nothing`. Read the underlying value safely with `age.Value` only after confirming `HasValue` (otherwise `.Value` throws `InvalidOperationException`); safer alternatives are `age.GetValueOrDefault()` or `If(age, 0)`. Assigning a plain `Integer` to `Integer?` is an implicit widening conversion; unboxing a `Nullable(Of T)` with no value to `Object` produces `Nothing`.
- id: vbnet-null-03
  answer: |-
    `If(a, b)` (two arguments) is the null-coalescing operator: it returns `a` if `a` is not `Nothing`, otherwise `b`; `b` is evaluated only when needed (short-circuit). `If(condition, trueResult, falseResult)` (three arguments) is the type-safe conditional operator: it evaluates only the selected branch and infers a common result type from both branches.

    `IIf(condition, trueExpr, falseExpr)` is a legacy function that always evaluates both branches before choosing one, returns `Object`, and historically required `Option Strict Off` for loose conversions. That means side effects happen in the skipped branch and a null dereference in the unused branch can still throw, e.g. `IIf(obj IsNot Nothing, obj.Length, 0)` throws when `obj` is `Nothing`.

    Prefer `If` because it short-circuits, is statically typed (works under `Option Strict On`), avoids wasted work/exceptions, and gives better performance.
- id: vbnet-null-04
  answer: |-
    `Is` / `IsNot` test reference identity and cannot be overloaded; `Is Nothing` is the unambiguous, idiomatic null test for reference types (and for `Nullable(Of T)`).

    `=` is a value/equality operator subject to overload resolution and implicit conversions. On a type with an overloaded `=` operator, `obj = Nothing` invokes that operator with a `Nothing` argument, which can produce surprising results or throw, and under `Option Strict On` some `= Nothing` comparisons fail to compile because no matching operator exists. `Is Nothing` never calls user code, never converts, and compiles consistently for any reference or nullable type.

    Example: `If customer Is Nothing Then Return` rather than `If customer = Nothing Then Return`.
- id: vbnet-errors-01
  answer: |-
    Structure:
    ```vb
    Try
        ' code that may throw
    Catch ex As SpecificException
        ' handle that exception
    Catch ex As Exception
        ' handle other exceptions
    Finally
        ' cleanup
    End Try
    ```
    At least one `Catch` or a `Finally` is required. `Catch` clauses are tested in order, so put the most specific exception types first. `Finally` runs whenever control leaves the `Try` block: after normal completion, after a handled exception (including `Exit Try`), and also when an exception is unhandled and propagating up the call stack — before the exception reaches the caller. It is the right place for releasing resources; for `IDisposable` objects prefer `Using ... End Using`, which compiles to `Try/Finally`.
- id: vbnet-errors-02
  answer: |-
    `Catch ex As IOException When ex.Message.Contains("disk")` attaches a boolean predicate to a `Catch` clause. The filter is evaluated before the exception handler is entered; if it is `False`, that `Catch` is skipped and the exception continues to later `Catch` clauses or propagates outward as if this frame had not caught it.

    Advantages over catching then re-checking and rethrowing: the stack is not unwound until a handler actually accepts the exception, so call-frame state and diagnostics remain intact; you never "catch" an exception you cannot handle (which would otherwise reset stack traces via `Throw ex` and could mask the original failure); and it avoids extra control flow and nested `If` blocks inside `Catch`.
- id: vbnet-errors-03
  answer: |-
    `Throw` (bare) rethrows the exception currently being handled, preserving its original stack trace and exception object.

    `Throw ex` throws the caught exception object as a fresh throw at that line, resetting the stack trace to the current method and discarding the original throw site — making debugging much harder.

    Always use bare `Throw` to rethrow from the same `Catch`. If you must rethrow from a different method or after asynchronous work, wrap with `ExceptionDispatchInfo.Capture(ex).Throw()` to preserve the original stack trace. When wrapping in a new exception, pass `ex` as the `InnerException`: `Throw New InvalidOperationException("...", ex)`.
- id: vbnet-errors-04
  answer: |-
    Legacy (unstructured) handling uses `On Error GoTo label`, `On Error Resume Next`, `On Error GoTo 0`, `Resume`/`Resume Next`, and the global `Err` object (`Err.Number`, `Err.Description`, `Err.Source`, `Err.Raise`). It jumps to labeled handlers within a procedure and relies on a single mutable `Err` state.

    Structured `Try/Catch/Finally` is preferred because it scopes handlers lexically to the code that can throw, supports typed exception hierarchy and `When` filters, guarantees cleanup via `Finally`/`Using`, preserves stack traces and inner exceptions, nests cleanly, is interoperable with .NET/CLS exceptions, and avoids the spaghetti control flow and silently swallowed errors of `On Error Resume Next`. `On Error` remains only for maintaining old VB code.
- id: vbnet-linq-01
  answer: |-
    ```vb
    Imports System.Linq

    Dim names = From cust In customers
                Where cust.Age >= 18
                Order By cust.Name
                Select cust.Name
    ```
    Keywords: `From` introduces the data source and a range variable (`cust`); `Where` filters elements by a predicate; `Select` projects each element into a result shape (an anonymous type is common, e.g. `Select New With {cust.Name, cust.City}`); `Order By` sorts. Other common clauses include `Let`, `Distinct`, `Skip`, `Take`, `Group By`, `Join`, and `Into`. The result is an `IEnumerable(Of T)` or `IQueryable(Of T)` depending on the source type.
- id: vbnet-linq-02
  answer: |-
    ```vb
    Dim byCustomer = From ord In orders
                     Group By ord.CustomerId Into Group,
                                                Total = Sum(ord.Amount),
                                                OrderCount = Count()
    ```
    `Group By <key expression> Into <aggregates>` groups elements sharing a key; `Into Group` exposes the `IGrouping(Of TKey, TElement)` of elements in each group, and aggregate functions inside `Into` — `Count()`, `Sum(expr)`, `Average(expr)`, `Min(expr)`, `Max(expr)` — compute per-group values. The result is a sequence of anonymous types containing the key plus the named aggregates.

    Alternative form: `Group ord By ord.CustomerId Into Group, Total = Sum(ord.Amount)`.
- id: vbnet-linq-03
  answer: |-
    `Aggregate` is a VB query keyword that reduces a sequence to a single scalar value (or a single anonymous type with several aggregate results), always ending with an `Into` clause containing aggregate functions:
    ```vb
    Dim total = Aggregate n In numbers
                Where n > 0
                Into Sum(n)

    Dim stats = Aggregate n In numbers Into Count(), Average(n)
    ```
    `From`, by contrast, starts a query that produces a sequence of elements and is normally followed by clauses such as `Where`, `Order By`, `Select`, or `Group By`. In fact `Aggregate ... Into ...` is the reduction form of a query: `From` yields many rows, `Aggregate`/`Into` collapses them to one result, and `Into` must be the final clause of an `Aggregate` query.
- id: vbnet-linq-04
  answer: |-
    Deferred (lazy) execution means a LINQ query variable stores only the query definition/expression tree, not the results. Code runs when the query is enumerated — via `For Each`, `GetEnumerator()`, or an operator that forces enumeration. Consequences: the source can change between definition and use, and side effects or exceptions occur at enumeration time, not at query creation.

    Force immediate execution by materializing or aggregating:
    ```vb
    Dim list = query.ToList()
    Dim arr = query.ToArray()
    Dim dict = query.ToDictionary(Function(x) x.Id)
    Dim n = query.Count()
    Dim first = query.FirstOrDefault()
    ```
    `ToLookup()`, `Sum()`, `Any()`, `Single()`, and `Average()` also execute immediately. For LINQ to SQL/EF, translation to SQL happens on enumeration; `ToList()` freezes results in memory.
- id: vbnet-events-01
  answer: |-
    Declare a class-level field with `WithEvents` and attach a handler with `Handles`:
    ```vb
    Private WithEvents _button As Button

    Private Sub Button_Click(sender As Object, e As EventArgs) _
        Handles _button.Click
        ' handle click
    End Sub
    ```
    `WithEvents` tells the compiler to auto-subscribe the listed handlers when an object is assigned to the field and to unsubscribe when the field is reassigned or set to `Nothing`. The field must be a class-level (not local) variable of a type that exposes events. One procedure can list multiple events separated by commas, and multiple procedures can handle the same event. Designer-generated code in WinForms uses this pattern.
- id: vbnet-events-02
  answer: |-
    `AddHandler eventSource.SomeEvent, AddressOf HandlerMethod` subscribes a method to an event at runtime; `RemoveHandler eventSource.SomeEvent, AddressOf HandlerMethod` unsubscribes it. `AddressOf` produces a delegate pointing to the named method (a method-group delegate) matching the event's delegate type.

    Use `AddHandler`/`RemoveHandler` instead of `WithEvents`/`Handles` when: the event source is a local variable, parameter, array element, or collection item rather than a field; the source is created dynamically or unknown at compile time; you need conditional or repeated subscription; or you must explicitly detach handlers to avoid memory leaks (long-lived publisher holding a subscriber alive). Always pair them, removing with the same target and method.

    ```vb
    AddHandler timer.Elapsed, AddressOf OnElapsed
    ' ...
    RemoveHandler timer.Elapsed, AddressOf OnElapsed
    ```
- id: vbnet-events-03
  answer: |-
    Simple declaration and raising:
    ```vb
    Public Event ThresholdExceeded As EventHandler(Of ThresholdEventArgs)

    Protected Sub OnThresholdExceeded(value As Integer)
        RaiseEvent ThresholdExceeded(Me, New ThresholdEventArgs(value))
    End Sub
    ```
    `RaiseEvent` is allowed only inside the class/structure/module that declares the event. Handlers are `Sub`s with a signature matching the event delegate: `Private Sub Handler(sender As Object, e As ThresholdEventArgs) Handles obj.ThresholdExceeded` or wired with `AddHandler`. `sender` is typically the raising object (`Me`), and `e` carries event data via a class derived from `EventArgs`.

    A custom event gives explicit control over storage and invocation:
    ```vb
    Public Custom Event ThresholdExceeded As EventHandler(Of ThresholdEventArgs)
        Private _handlers As EventHandler(Of ThresholdEventArgs)
        AddHandler(value As EventHandler(Of ThresholdEventArgs))
            _handlers = CType(Delegate.Combine(_handlers, value), EventHandler(Of ThresholdEventArgs))
        End AddHandler
        RemoveHandler(value As EventHandler(Of ThresholdEventArgs))
            _handlers = CType(Delegate.Remove(_handlers, value), EventHandler(Of ThresholdEventArgs))
        End RemoveHandler
        RaiseEvent(sender As Object, e As ThresholdEventArgs)
            Dim h = _handlers
            If h IsNot Nothing Then h(sender, e)
        End RaiseEvent
    End Event
    ```
    Copying `_handlers` to a local before invocation avoids a null race.
- id: vbnet-events-04
  answer: |-
    Choose `WithEvents`/`Handles` for declarative, compile-time wiring to long-lived class-level fields (typical WinForms controls and designer code): concise, self-documenting, automatically unwired when the field is replaced, with no manual subscription bookkeeping. Its limits: field-only, event names fixed at compile time, subscription lifetime tied to the field.

    Choose `AddHandler`/`RemoveHandler` for dynamic or conditional wiring: local variables, parameters, elements of collections, runtime-created objects, interface-typed sources, or cases where you must detach handlers precisely (e.g., short-lived publishers or to prevent leaks). It is more verbose and requires explicit cleanup, but gives full control over when and how often a handler is attached.
- id: vbnet-oop-01
  answer: |-
    `Inherits` is class inheritance: `Public Class Dog Inherits Animal`. The derived class gets the base class's members, can override `Overridable`/`MustOverride` members, and is assignable to the base type. VB supports only single class inheritance — at most one `Inherits` clause (placed as the first statement inside the class); without it, the class implicitly inherits `System.Object`.

    `Implements` adopts one or more interfaces: `Public Class Dog Inherits Animal Implements ITrainable, IPet`. Each interface member must be implemented, either by name matching or explicitly with `Public Sub Sit() Implements ITrainable.Sit`. A class can implement many interfaces.

    So: one `Inherits` (implementation inheritance), unlimited `Implements` (contract implementation). Structures cannot use `Inherits` but can use `Implements`; interfaces can inherit multiple interfaces.
- id: vbnet-oop-02
  answer: |-
    `MustInherit` marks an abstract class that cannot be instantiated directly; it exists to be inherited from and may contain `MustOverride` members.

    `MustOverride` declares an abstract member (allowed only in a `MustInherit` class) with no implementation; every non-abstract derived class must supply an `Overrides` implementation.

    `Overridable` marks a virtual member with a default implementation that derived classes may replace with `Overrides`. Members are not overridable by default in VB.

    `Overrides` provides a new implementation for an inherited `Overridable` or `MustOverride` member.

    `NotOverridable` can be applied to an `Overrides` member to stop further overriding in derived classes; an `Overrides` member is already non-overridable by default, so combine `Overridable Overrides` if you want to permit further overriding.

    (Separately, `Shadows` hides an inherited member by name rather than overriding it, so virtual dispatch does not apply.)
- id: vbnet-oop-03
  answer: |-
    `Shared` declares a static member that belongs to the type itself rather than to any instance: one copy exists for the whole AppDomain, initialized once (optionally in `Shared Sub New`). Shared methods cannot access instance fields or `Me`, and shared fields/properties are common state across all objects.

    An instance member (default) belongs to each object created with `New`; every instance has its own field values and can access instance and shared members.

    Access a shared member through the class name: `Math.Abs(-1)`, `MyClass.DefaultTimeout`. Accessing it via an instance variable is permitted but produces warning BC42025 and should be avoided.
- id: vbnet-oop-04
  answer: |-
    `Me` refers to the current object instance. Calls made through `Me` to `Overridable` members use virtual dispatch, so they bind to the runtime type's implementation (a derived class's override).

    `MyBase` refers to the base class's implementation of members from the current instance; `MyBase.Method()` bypasses virtual dispatch to call the base version, typically from inside an `Overrides` method before/after added behavior. Note `MyBase` is not an object you can cast to another type.

    `MyClass` also refers to the current instance, but calls to `Overridable` members through `MyClass` are bound non-virtually to the implementation in this class, ignoring any override in derived classes.

    `MyClass` differs from `Me` when the current class calls an overridable method and a derived class overrides it: `Me.DoWork()` runs the derived override, while `MyClass.DoWork()` runs this class's `DoWork`. `Me` and `MyClass` are instance-only; neither can be used in `Shared` members.
- id: vbnet-convarr-01
  answer: |-
    `CType(expression, Type)` performs any defined widening or narrowing conversion between types, including primitive conversions (`CType("42", Integer)`), boxing/unboxing, and user-defined `Operator Widening`/`Narrowing` conversions. It compiles only when the compiler knows a conversion exists; otherwise it is a compile error, and invalid values throw at runtime (`InvalidCastException`, `FormatException`, `OverflowException`). Use it when an actual value conversion is needed.

    `DirectCast(expression, Type)` requires a compile-time inheritance/implementation relationship (or unboxing to the exact value type) and performs no data conversion or user-defined operators — only a runtime type check/cast. It is faster than `CType` for reference casts and throws `InvalidCastException` on mismatch. Use it when you know the object's runtime type is a derived type or implements the target interface.

    `TryCast(expression, Type)` does the same reference cast as `DirectCast` but returns `Nothing` instead of throwing on failure. It works only on reference types and reference-constrained type parameters — a value type or `Nullable(Of T)` target is a compile error (e.g. `TryCast(o, Integer?)` fails). Use it when failure is expected and you want to test the result without exception handling.
- id: vbnet-convarr-02
  answer: |-
    A widening conversion always succeeds and never loses information: `Integer` → `Long`, `Integer` → `Double`, `String` → `Object`, derived class → base class/interface. The compiler performs it implicitly.

    A narrowing conversion can lose precision/range or fail at runtime: `Long` → `Integer`, `Double` → `Integer`, `Object` → `String`, base class → derived class. It requires an explicit conversion.

    With `Option Strict On`, widening conversions remain implicit, while every narrowing conversion and late-bound call is a compile-time error unless you make the conversion explicit with `CType`, `DirectCast`, `TryCast`, or a conversion function such as `CInt`. With `Option Strict Off`, implicit narrowing is allowed and can cause silent data loss or runtime cast exceptions.
- id: vbnet-convarr-03
  answer: |-
    Yes — VB.NET arrays are always zero-based; the lower bound is fixed at 0 and you cannot declare custom lower bounds such as `Dim a(1 To 10) As Integer` (compile error). Only `0 To n` form is allowed.

    In `Dim a(n) As Integer`, `n` is the **upper bound**, not the length: the array has `n + 1` elements indexed `0` through `n`. So `Dim a(10) As Integer` gives 11 elements, and `Dim a(-1) As Integer` is an empty array.

    Resize while keeping contents with `ReDim Preserve a(newUpperBound)`:
    ```vb
    Dim a(2) As Integer          ' 3 elements: 0..2
    ReDim Preserve a(5)          ' 6 elements: 0..5, values 0..2 kept
    ```
    `ReDim` without `Preserve` creates a fresh array and discards existing contents. With `Preserve`, only the upper bound of the last dimension can change (rank and other dimensions must stay the same); `Array.Resize(arr, newLength)` is an alternative that preserves contents (and uses `newLength`, not upper bound).
- id: vbnet-convarr-04
  answer: |-
    `CInt`, `CStr`, `CDbl` are VB's built-in type-conversion functions: `CInt(x)` converts to `Integer` (rounding to nearest, ties to even), `CStr(x)` converts to `String`, `CDbl(x)` converts to `Double`. They are VB-specific, culture-aware conversions (e.g. `CStr` respects locale), roughly analogous to `Convert.ToInt32`, `Convert.ToString`, `Convert.ToDouble` but with VB rounding semantics; related ones include `CLng`, `CBool`, `CDec`, `CDate`. They are checked at runtime and throw on overflow/invalid format.

    Use `&` (not `+`) for string concatenation because `+` is overloaded for both numeric addition and string concatenation. With `Option Strict Off`, `"10" + 5` may be interpreted as numeric addition (`15`) or throw an `InvalidCastException` depending on types; with `Option Strict On`, `"10" + 5` is a compile error. `&` always converts operands to strings and concatenates, so `"10" & 5` reliably yields `"105"` under any `Option Strict` setting.
