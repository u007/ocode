- id: vbnet-syntax-01
  answer: |
    Declare with Dim: `Dim age As Integer = 30`, `Dim name As String`, or multiple `Dim x, y As Integer`. Statements are normally terminated by a newline; a colon `:` can separate several statements on one line. Continue a statement across lines with a space followed by an underscore `_` at the end of the line, for example `Dim total As Integer = _ first + second`.
- id: vbnet-syntax-02
  answer: |
    `Option Explicit On` requires every variable to be declared with `Dim` (or a parameter) before use. `Option Infer On` allows the compiler to infer a local variable's type from its initializer, as in `Dim n = 5`. `Option Strict On` forbids implicit narrowing conversions and late binding, requiring explicit conversions and declared types. It matters because it prevents silent data loss, overflow, run-time failures, and accidental use of untyped/dynamic variables.
- id: vbnet-syntax-03
  answer: |
    A `Class` is a template from which multiple objects can be instantiated; it can inherit from a base class, implement interfaces, and contain instance and `Shared` members. A `Module` cannot be instantiated or inherited from and represents essentially a single implicit instance; its members are implicitly `Shared` and are accessed through the module name, for example `ModuleName.DoWork()`.
- id: vbnet-syntax-04
  answer: |
    A `Sub` performs an action and returns no value, so it has no `As` return type and no `Return value`. A `Function` declares a return type, for example `Function Add(a As Integer, b As Integer) As Integer`, and returns a value with `Return a + b`. Legacy VB also allows assigning to the function name inside the function, but `Return` is preferred.
- id: vbnet-props-01
  answer: |
    An auto-implemented property is declared without explicit `Get`/`Set` bodies, for example `Public Property Name As String`. The compiler generates a hidden backing field and trivial accessors. A full property declares its own private backing field and explicit `Get` and `Set` code, allowing validation, computed values, change notification, or side effects.
- id: vbnet-props-02
  answer: |
    The compiler-generated backing field is conventionally named `<Name>k__BackingField`, such as `<Name>k__BackingField` for `Name`, and should not be referenced directly in source. Initialize an auto-property at declaration: `Public Property Count As Integer = 42`. It can also be assigned in a constructor.
- id: vbnet-props-03
  answer: |
    Declare only a getter with `Public ReadOnly Property Name As String ... Get ... End Get`, or only a setter with `Public WriteOnly Property Name As String ... Set(value) ... End Set`. A `ReadOnly` auto-implemented property is allowed, for example `Public ReadOnly Property Name As String = "unknown"`; it has no setter, although a constructor may set it during construction. There is no `WriteOnly` auto-implemented property because there would be no getter access to the generated field.
- id: vbnet-props-04
  answer: |
    A default property lets clients use an object as though it were the indexed thing itself, for example `Public Default Property Item(index As Integer) As String` allows `value = obj(0)` instead of `value = obj.Item(0)`. A type may have only one default property, and it must be an indexed property with at least one parameter; it cannot be `Shared`.
- id: vbnet-null-01
  answer: |
    `Nothing` represents the default value of a type. For a reference type it means a null reference: the variable points to no object. For a value type there is no null reference; `Nothing` means the type's default value, such as `0` for `Integer`, `False` for `Boolean`, or the zeroed fields of a structure.
- id: vbnet-null-02
  answer: |
    Declare a nullable value type as `Dim x As Nullable(Of Integer)` or with VB's lifted syntax `Dim x As Integer? = Nothing`. Check `x.HasValue` or `x IsNot Nothing`, then read safely with `x.Value`; `GetValueOrDefault()` returns the underlying default when there is no value. Accessing `Value` when `HasValue` is `False` throws `InvalidOperationException`.
- id: vbnet-null-03
  answer: |
    `IIf(condition, trueValue, falseValue)` is a function, so all arguments are evaluated before the call, results are boxed/common-typed as `Object`, and exceptions or side effects can occur in the branch that is not selected. The `If` operator is short-circuiting/lazy: `If(a, b)` is null-coalescing (return `a` if it is not `Nothing`, otherwise `b`), and `If(cond, x, y)` is a ternary-style conditional that evaluates only the selected branch and preserves stronger typing.
- id: vbnet-null-04
  answer: |
    `Is Nothing` and `IsNot Nothing` perform a direct reference-null test. Using `= Nothing` invokes the type's overloaded equality operator where one exists, which may compare values rather than identity, be expensive, or behave unexpectedly for custom types. `Is Nothing` states the intent clearly and avoids operator overloads.
- id: vbnet-errors-01
  answer: |
    Syntax is `Try` (protected code), one or more `Catch [ex As ExceptionType]` blocks (handled exceptions), an optional `Finally` block (cleanup), then `End Try`. Matching is in order; only one `Catch` handles a given exception. `Finally` runs whenever the `Try` block is exited normally, by exception, or by `Return`/`Exit Try`, before control leaves, except in extreme cases such as process termination or certain fatal failures.
- id: vbnet-errors-02
  answer: |
    A filter, `Catch ex As IOException When ex.HResult = ...`, adds an extra Boolean condition that decides whether that `Catch` handles the exception. The filter is evaluated before the stack is unwound, preserving the original call stack and making the decision inspectable by the debugger/exception mechanism. Catching everything and re-checking inside loses that pre-unwind filtering and can obscure the original context; if the inner check fails, rethrowing is awkward.
- id: vbnet-errors-03
  answer: |
    Bare `Throw` inside a `Catch` rethrows the current exception preserving its original stack trace and identity. `Throw ex` throws the variable again but resets the stack trace to the current throw point, making it look as if the exception originated in the handler. Preserve diagnostics with bare `Throw` when simply propagating; use `Throw New ...` when deliberately replacing the exception.
- id: vbnet-errors-04
  answer: |
    Legacy unstructured handling uses `On Error GoTo label` or `On Error Resume Next`, jumps to labels on error, inspects the global `Err` object (`Err.Number`, `Err.Description`), and uses `Resume`/`Resume Next` to retry or skip. It is error-prone, has no typed exception discrimination or guaranteed cleanup, and flows via labels. Structured `Try/Catch/Finally` scopes handling, distinguishes exception types, guarantees cleanup, and composes with normal control flow.
- id: vbnet-linq-01
  answer: |
    Example: `Dim result = From p In people Where p.Age >= 18 Select p.Name`. Keywords are `From` (range variable and data source), `Where` (filter predicate), and `Select` (projection). Additional common keywords include `Order By`, `Group By ... Into`, `Join`, `Let`, and `Distinct`.
- id: vbnet-linq-02
  answer: |
    Use `Group By` followed by `Into` to introduce aggregates over each group: `Dim result = From p In people Group p By p.City Into Group, Total = Sum(p.Salary), Count = Count()`. The `Group` aggregate collects the group's elements, while `Sum`, `Count`, `Average`, `Min`, and `Max` compute scalar aggregates for the `By` key group.
- id: vbnet-linq-03
  answer: |
    `Aggregate` starts a query that collapses a source sequence into a single value, for example `Dim total = Aggregate p In people Into Sum(p.Salary)`. `From` starts a general query producing a sequence of zero or more results. `Aggregate` is specifically for one-result aggregation rather than row-by-row projection/filtering.
- id: vbnet-linq-04
  answer: |
    Most LINQ query operators are deferred: building the query does not enumerate the source; execution happens when the query is iterated or a terminal operator runs, and later source changes can affect results. Force immediate execution by materializing, for example `.ToList()`, `.ToArray()`, or by calling `Count()`, `First()`, or iterating with `For Each`.
- id: vbnet-events-01
  answer: |
    Declare a field `WithEvents`: `Private WithEvents btn As Button`. A handler method opts into a specific event with a `Handles` clause, for example `Private Sub Btn_Click(...) Handles btn.Click`. The compiler generates wiring code for the currently assigned object; assigning a new object to `btn` rewires the handler to the new object's event and unwires the old one.
- id: vbnet-events-02
  answer: |
    `AddHandler source.Event, AddressOf handler` subscribes a delegate at run time; `RemoveHandler source.Event, AddressOf handler` unsubscribes the same delegate. `AddressOf` creates a delegate referring to the handler method. They are required when the source is not a `WithEvents` field, when subscription is conditional/dynamic, when subscribing to instances not known at declaration, or when explicit control/removal is needed.
- id: vbnet-events-03
  answer: |
    Declare `Public Event ValueChanged(newValue As Integer)` on the class, then raise it with `RaiseEvent ValueChanged(42)`. Handlers declare matching parameters, for example `Private Sub Handler(newValue As Integer) Handles obj.ValueChanged`, and receive the exact arguments passed to `RaiseEvent`. For general .NET-style events, the handler signature is typically `(sender As Object, e As EventArgs)` or a derived args type.
- id: vbnet-events-04
  answer: |
    Choose `WithEvents`/`Handles` for a known field whose events are handled for its lifetime; it is declarative and automatically rewires on reassignment. Choose `AddHandler`/`RemoveHandler` for dynamic, conditional, multiple-instance, temporary, or explicitly removable subscriptions, and whenever the sender is not held in a `WithEvents` field. Explicit removal is also important to avoid keeping subscribers alive through long-lived publishers.
- id: vbnet-oop-01
  answer: |
    `Inherits` specifies the single base class whose implementation is inherited. `Implements` lists interfaces whose contracts the class must implement. A class can inherit from at most one base class but can implement any number of interfaces. Interfaces themselves can inherit multiple interfaces.
- id: vbnet-oop-02
  answer: |
    `Overridable` marks a member in a base class as replaceable by derived classes. `Overrides` marks a derived member as replacing a base `Overridable`/`MustOverride` member. `MustOverride` declares an abstract member with no base implementation that derived classes must override; its containing class must be `MustInherit`. `MustInherit` marks a class abstract so it cannot be instantiated directly. `NotOverridable` prevents overriding a member; it is the default state for methods and properties not marked `Overridable`/`MustOverride`.
- id: vbnet-oop-03
  answer: |
    `Shared` means the member belongs to the type rather than to any one instance: there is one copy/state for the type, it is not called through a particular object, and polymorphism/`Me` instance state are unavailable. Access it through the type name, for example `ClassName.SharedMethod()` or `ClassName.SharedField`. Instance members require an object instance.
- id: vbnet-oop-04
  answer: |
    `Me` is the current instance and dispatches `Overridable` calls virtually to the most-derived override. `MyBase` calls the direct base class implementation, bypassing overrides of the current/derived class. `MyClass` calls the implementation defined in the current class, bypassing overrides in derived classes. Thus `MyClass` differs from `Me` when a derived class has overridden the member: `MyClass.Foo()` runs this class's `Foo`, while `Me.Foo()` runs the derived override.
- id: vbnet-convarr-01
  answer: |
    `CType(obj, T)` performs a general conversion to type `T`, including numeric/string conversions and reference casts, throwing if conversion fails. `DirectCast(obj, T)` performs only a reference or unboxing cast with no custom conversion logic, failing fast on an incompatible type; it is appropriate when you know the runtime type is compatible. `TryCast(obj, T)` performs a reference cast that returns `Nothing` instead of throwing when the cast is impossible; it applies only to reference conversions.
- id: vbnet-convarr-02
  answer: |
    A widening conversion converts to a type that can hold all values of the source without loss, such as `Integer` to `Long` or `Long` to `Double` (subject to precision caveats). A narrowing conversion may lose magnitude/precision or fail, such as `Long` to `Integer` or `Double` to `Integer`. With `Option Strict On`, implicit widening conversions and calls are allowed, while implicit narrowing conversions require an explicit conversion such as `CType`, `CInt`, or `DirectCast`.
- id: vbnet-convarr-03
  answer: |
    Yes, VB arrays are zero-based. The number in `Dim a(n)` is the upper bound, not the element count, so `Dim a(2)` creates three elements with indices `0`, `1`, and `2`. Resize while preserving contents with `ReDim Preserve a(9)`; without `Preserve`, `ReDim` clears existing values.
- id: vbnet-convarr-04
  answer: |
    `CInt(x)`, `CDbl(x)`, and `CStr(x)` explicitly convert a value to `Integer`, `Double`, and `String` respectively, throwing on invalid input. Use `&` for concatenation because it always treats operands as strings (converting non-strings as needed). `+` is numeric addition when operands are numeric, and with `Option Strict Off` a string plus a number may be interpreted as numeric addition after conversion rather than concatenation, yielding surprising results.
