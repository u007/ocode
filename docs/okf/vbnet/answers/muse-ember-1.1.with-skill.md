- id: vbnet-syntax-01
  answer: |
    Declare a variable with `Dim name As Type`, optionally with an initializer: `Dim count As Integer = 0`. A type can sometimes be inferred from the initializer, but the declared form is explicit. VB statements normally end at the end of the line; a colon `:` can separate multiple statements on one line, and no semicolon is used. To continue a statement on the next line, end the line with an underscore continuation marker, normally preceded by a space, for example:
    `Dim total As Integer = first + _`
    `    second`
    Modern VB also allows implicit line continuation inside parentheses or brackets.
- id: vbnet-syntax-02
  answer: |
    Option Explicit controls whether every variable inside a module, class, or procedure must be explicitly declared with Dim, Const, paramters, etc. With Option Explicit On, an undeclared variable is a compile error; with Off, assigning an undeclared name implicitly creates a Variant/Object variable.
    Option Infer controls local type inference. With Option Infer On, Dim x = 5 infers x As Integer from the initializer. With Off, Dim x = 5 is not allowed without an explicit type, and Dim x As Integer = 5 is required.
    Option Strict controls explicitness of conversions and late binding. With Option Strict On, the compiler forbids implicit narrowing conversions and most late binding (e.g. calling a member on Object without CType). Widening conversions remain implicit.
    Option Strict On matters because it catches lossy or failing conversions, type errors, and accidental late-bound calls at compile time instead of at runtime, reducing overflow, data-loss, and InvalidCastException bugs.
- id: vbnet-syntax-03
  answer: |
    A `Class` defines a type whose instances can be created, can hold per-instance state, can inherit from one base class (`Inherits`), implement interfaces, and have constructors. A `Module` is a non-instantiable container for shared/static-like members: it has no instance state, cannot be inherited from, cannot implement interfaces in the normal class sense, and its members belong to the module itself rather than to objects. Module members can be referenced unqualified inside the module and module-qualified outside it. A VB `Module` is broadly analogous to a C# static class, while a `Class` is an ordinary instantiable type.
- id: vbnet-syntax-04
  answer: |
    A Sub performs an action and has no return value; a Function performs an action and returns a value of its declared As type (or to the caller).
    A Function returns by assigning to the function-name identifier and/or using Exit Function, or in modern VB by using Return expression, which assigns and exits:
      Function Double(n As Integer) As Integer
          Return n * 2
      End Function
    Historically and still validly: Double = n * 2. A Function can have no Return and return the type's default (Nothing/0).
- id: vbnet-props-01
  answer: |
    An auto-implemented property is declared without explicit Get/Set bodies, for example `Public Property Name As String`. The compiler generates a hidden backing field whose accessor simply reads or writes it. In a full property, you declare your own backing field, such as `Private _name As String`, and write the `Get` returning it and `Set` assigning `Value`. The full form allows validation, transformation, lazy initialization, change notification, computed values, or other logic that a trivial auto-implemented property cannot perform.
- id: vbnet-props-02
  answer: |
    For an auto-implemented property Public Property Name As String, VB generates a compiler backing field conventionally named _Name (underscore + property name).
    Initialize with a default value after the type:
      Public Property Name As String = "unknown"
      Public Property Count As Integer = 42
    The type determines the default if no initializer is given (Nothing for reference types, 0/False for most value types).
- id: vbnet-props-03
  answer: |
    Declare `Public ReadOnly Property Total As Integer ... End Property` with only a `Get` block, or `Public WriteOnly Property Total As Integer ... End Property` with only a `Set` block. An auto-implemented property can be `ReadOnly`: `Public ReadOnly Property Total As Integer = 0`; the compiler supplies only the getter and a read-only backing field. A `WriteOnly` property cannot usefully be auto-implemented because there is no getter through which its auto-generated storage would ordinarily be read.
- id: vbnet-props-04
  answer: |
    A default property is a property (usually an indexer) marked Default that lets the containing object be used as if it were the property/indexer itself:
      Public Default ReadOnly Property Item(index As Integer) As String
      ' use obj(0) instead of obj.Item(0)
    Constraint: a class or structure can have only one default property. In VB it is normally parameterized (like an indexer); you cannot declare two defaults and disambiguate by overload return type alone.
- id: vbnet-null-01
  answer: |
    `Nothing` represents the default value of a type. For a reference type such as `Object`, `String`, or a class, it is a null reference: no object exists. For a value type, assigning or comparing with `Nothing` gives the type's default value: `0` for an integer, `False` for a Boolean, or a zero-initialized structure. For `Nullable(Of T)`, `Nothing` means it has no value (`HasValue` is `False`). Thus `Nothing` for a non-nullable value type is not a null object reference; it is simply that type's zero/default value.
- id: vbnet-null-02
  answer: |
    Declare a nullable value type with ? or Nullable(Of T):
      Dim n As Integer? = Nothing
      Dim m As Nullable(Of Integer) = 5
    Check HasValue before reading Value:
      If n.HasValue Then
          Dim v As Integer = n.Value
      End If
    Reading .Value when Nothing throws InvalidOperationException. Safe alternatives: n.GetValueOrDefault(), n.GetValueOrDefault(0), or If(n.HasValue, n.Value, defaultValue). Assigning Nothing sets HasValue = False.
- id: vbnet-null-03
  answer: |
    The two-argument `If(a, b)` operator is null-coalescing: it returns `a` if `a` is not `Nothing`, otherwise it returns `b`. A three-argument `If(condition, truePart, falsePart)` is a short-circuit conditional expression. By contrast, `IIf(condition, truePart, falsePart)` is a function call, so VB evaluates its arguments before the call; both branches may execute, causing unnecessary work, side effects, or exceptions such as divide-by-zero or `NullReferenceException`. `If` is preferred because evaluation is lazy/short-circuiting, types are handled better, and it works naturally for both null-coalescing and conditional selection.
- id: vbnet-null-04
  answer: |
    Is Nothing / IsNot Nothing tests reference identity: is this variable actually pointing at no object. = Nothing tests value equality.
    = can invoke an overloaded = operator or the object's equality logic, may return True/False based on custom semantics, may throw, or may do a conversion, so it is not a pure null check. Is Nothing bypasses equality overloading and directly checks for a null reference, which is the correct, predictable test for reference types. It also avoids the VB warning/behavior confusion around comparing objects with = Nothing.
- id: vbnet-errors-01
  answer: |
    The structure is:
    `Try`
    `    ' protected statements`
    `Catch ex As SpecificException`
    `    ' handle matching exceptions`
    `Catch ex As Exception`
    `    ' handle other exceptions`
    `Finally`
    `    ' cleanup`
    `End Try`
    Catch clauses are tested in order for a compatible exception. The `Finally` block runs after the `Try` completes and after any selected `Catch` block, whether the code succeeded, handled an exception, or is propagating an exception. It also runs before a `Return` or exit from the `Try` takes effect. It is intended for cleanup such as closing or disposing resources, although process termination or certain catastrophic failures can prevent it from running.
- id: vbnet-errors-02
  answer: |
    Catch ... When filter adds a condition evaluated by the runtime before the Catch block runs, e.g.:
      Try
          ...
      Catch ex As InvalidOperationException When ex.Message.Contains("x")
          ' handles only matching exceptions
      End Try
    If the filter is False, the exception continues to propagate to an outer handler as if this Catch did not match, preserving the original stack trace and without unwinding into the block.
    Use it instead of Catch-then-check-then-Rethrow because filtering avoids entering/exiting the block, avoids having to write Throw (which resets stack info in some cases) / Rethrow manually, and lets conditional handling be expressed declaratively in one clause.
- id: vbnet-errors-03
  answer: |
    Inside a `Catch ex As Exception` block, use bare `Throw` to rethrow the current exception. This preserves the exception object and its original stack trace, retaining where the failure originated. `Throw ex` throws `ex` as though it were a new throw at the current location; it resets/truncates the stack trace to the rethrow point and loses the original failure context. Therefore bare `Throw` is correct for “I caught it, but I do not handle it here,” while `Throw ex` should be avoided for rethrowing. `Throw New SomeException(...)` is for creating a different exception.
- id: vbnet-errors-04
  answer: |
    Legacy handling is line-oriented, unstructured control flow:
      On Error GoTo Handler
      ' ... code that may fail ...
      On Error GoTo -1 ' disable
      Exit Sub
    Handler:
      ' inspect global Err.Number / Err.Description, then Resume, Resume Next, or Exit Sub
    Err is a global, mutable, procedure-oriented object; control jumps by label/line number, cleanup and scope are manual, and Resume semantics are error-prone.
    Structured Try/Catch/Finally is preferred because it is scoped to a block, supports typed Catch clauses and When filters, guarantees Finally cleanup, preserves stack traces, composes with using/disposal patterns, and avoids goto spaghetti and hidden global state.
- id: vbnet-linq-01
  answer: |
    A basic VB LINQ query has the form:
    `Dim names = From person In people`
    `            Where person.Age >= 18`
    `            Select person.Name`
    The required keywords are `From` and `In`, which introduce the range variable and source collection. `Where` filters the sequence, and `Select` projects each element into the result. Additional query keywords include `Order By`, `Group By`, `Join`, `Let`, and `Aggregate`. The result is normally a lazily evaluated sequence, not a materialized collection.
- id: vbnet-linq-02
  answer: |
    Use Group By to partition the source by a key, and Into to introduce the grouping variable and aggregates over each group:
      Dim q = From p In people
              Group p By p.City Into Group, AvgAge = Average(p.Age)
              Select City, Count = Group.Count(), AvgAge
    After grouping, individual p values are no longer directly available in Select; use the key (p.City, exposed as City) and aggregates/group functions in Into, e.g. Sum, Average, Count, Min, Max, or the default Group variable holding the group's elements.
- id: vbnet-linq-03
  answer: |
    `Aggregate` collapses a sequence into one or more scalar aggregate values using functions such as `Sum`, `Count`, `Min`, `Max`, or `Average`, for example:
    `Dim result = From n In numbers Aggregate x In numbers Into total = Sum(x), count = Count()`
    More precisely, within a query, `Aggregate item In source Into aggregateCalls` applies each aggregate function to the collected items. `From` introduces a range variable and normally produces a sequence with one result element per source element (subject to later operators); `Aggregate` instead consumes the sequence elements to compute summary values.
- id: vbnet-linq-04
  answer: |
    Deferred (lazy) execution means defining a LINQ query does not run it. The query is a recipe; execution happens only when the results are enumerated (For Each, Count, ToList, etc.), and re-enumeration re-runs against the then-current source data.
    Force immediate execution by materializing or aggregating it, e.g.:
      Dim list = q.ToList()
      Dim arr = q.ToArray()
      Dim n = q.Count() ' forces execution but does not cache results
    ToArray/ToList snapshot the results at that moment; subsequent source changes do not affect the materialized collection.
- id: vbnet-events-01
  answer: |
    Declare the source with `WithEvents`, then attach a handler using a `Handles` clause instead of writing `AddHandler`:
    `Private WithEvents btnSave As Button`
    `Private Sub btnSave_Click(sender As Object, e As EventArgs) Handles btnSave.Click`
    `End Sub`
    `Handles` needs a `WithEvents` variable, or `Me`/`MyBase`/`MyClass`. One method can handle several events comma-separated: `Handles btnSave.Click, btnApply.Click`. Reassigning the `WithEvents` variable rewires the handler automatically.
    Use `AddHandler`/`RemoveHandler` when `Handles` is structurally unavailable or dynamic wiring is needed: e.g. `Shared` events with no instance (`Handles SomeType.SharedEvent` does not compile, BC30506; use `AddHandler SomeType.SharedEvent, AddressOf OnIt`), events raised by a `Structure` (`WithEvents` variables cannot be typed as a structure, BC30413, so use `AddHandler`), handlers added/removed at runtime, or one handler selectively attached to objects not known as `WithEvents` variables.
- id: vbnet-events-02
  answer: |
    AddHandler subscribes a handler to an event at runtime: AddHandler source.EventName, AddressOf HandlerMethod. RemoveHandler unsubscribes the same delegate: RemoveHandler source.EventName, AddressOf HandlerMethod. AddressOf creates a delegate referring to the method (by name) so it can be attached/detached as an event handler.
    Use AddHandler/RemoveHandler instead of Handles when wiring must be dynamic or structural cases prevent Handles: the sender is created at runtime or chosen conditionally, you must unsubscribe, you wire many controls in a loop, the event is a Shared event with no instance (Handles SomeType.SharedEvent does not compile, BC30506; use AddHandler SomeType.SharedEvent, AddressOf OnIt), or the event is raised by a Structure (WithEvents variables cannot be typed as a structure, BC30413, so use AddHandler).
- id: vbnet-events-03
  answer: |
    Declare a custom event on the class, for example:
    `Public Event PriceChanged As EventHandler(Of PriceChangedEventArgs)`
    or a strongly typed delegate/event signature. Raise it only inside the declaring class with `RaiseEvent PriceChanged(Me, New PriceChangedEventArgs(newPrice))`. A handler receives the sender and an event-args object matching the event's delegate signature:
    `Private Sub OnPriceChanged(sender As Object, e As PriceChangedEventArgs) Handles product.PriceChanged`
    If the event uses a simpler delegate, the handler parameters match that delegate instead. The event keyword describes the notification contract; `RaiseEvent` performs the invocation.
- id: vbnet-events-04
  answer: |
    Choose WithEvents/Handles when the event source is a fixed, compile-time-known field/variable (or Me/MyBase/MyClass), the wiring is permanent for the object's lifetime, and you want declarative wiring with no AddHandler call. A Handles clause needs a WithEvents variable (or Me/MyBase/MyClass), wires the handler automatically, and one method can handle several events comma-separated: Handles btnSave.Click, btnApply.Click, avoiding duplicate handlers or repeated AddHandler calls for fixed sources.
    Choose AddHandler/RemoveHandler when wiring is dynamic: source instance is created at runtime, wiring is conditional, you must unsubscribe, you handle Shared events with no instance (Handles SomeType.SharedEvent does not compile, BC30506), or events are raised by a Structure (WithEvents variables cannot be typed as a structure, BC30413). AddHandler gives explicit subscribe/unsubscribe control at the cost of manual pairing.
- id: vbnet-oop-01
  answer: |
    `Inherits` derives from a base class and receives its inherited implementation and state; a class is an instance of that base type. `Implements` promises to satisfy one or more interface contracts without inheriting an implementation from them. A VB class can have at most one `Inherits` clause, but it can implement multiple interfaces separated by commas, for example `Inherits BaseClass` and `Implements IDisposable, IComparable`.
    VB binds each interface member explicitly. The class needs `Implements IFoo` and each implementing member needs its own clause: `Public Sub Dispose() Implements IDisposable.Dispose`. Matching names alone do not implement the interface.
- id: vbnet-oop-02
  answer: |
    MustInherit marks a class abstract: it cannot be instantiated directly and must be inherited from.
    MustOverride marks a method/property in a MustInherit class as abstract with no implementation; derived classes must override it. Overridable marks a base member as virtual, allowing derived overrides. Overrides marks a derived member as implementing/overriding a base Overridable or MustOverride member.
    NotOverridable seals an override so further derived classes cannot override it again: Public NotOverridable Overrides Sub F(). It is legal only together with Overrides; on a non-override member it is compile error BC31088. A member is non-overridable by default unless marked Overridable, while an Overrides member stays overridable unless marked NotOverridable.
    Note the interface contrast: Inherits reuses a base class implementation, whereas Implements requires Implements IFoo on the class and an explicit Implements clause on each interface member, e.g. Public Sub Dispose() Implements IDisposable.Dispose; matching names alone do not implement the interface.
- id: vbnet-oop-03
  answer: |
    A `Shared` member belongs to the type itself rather than to any particular object. There is one shared storage location for a shared field, and shared methods operate without an instance (`Me`). An instance member has separate state or behavior for each object and is normally accessed through an instance. A shared member is accessed through the type name, for example `ConfigurationLoader.Load()`, or unqualified within the declaring class/module where scopes permit. Shared members cannot directly access instance members without an explicit object reference. In a `Module`, members are effectively shared.
- id: vbnet-oop-04
  answer: |
    Me is the current instance with virtual dispatch: Me.F() calls the most-derived override in the actual runtime type.
    MyBase is the base-class implementation specifically: MyBase.F() calls the immediate base class's version, bypassing the current class's override, and accesses base-only members.
    MyClass is the class where the code is written, with non-virtual dispatch: MyClass.F() calls the implementation defined in that class, even if a derived class overrides F.
    MyClass differs from Me when F is overridden in a derived class: Me.F() dispatches to the override, MyClass.F() does not. MyClass is used to prevent virtual calls from constructors (where derived state is not yet initialized) and to avoid recursion through overrides.
- id: vbnet-convarr-01
  answer: |
    `CType(value, Type)` performs a general VB conversion: it can convert between numeric/string types, apply user-defined conversion operators, and perform reference casts, with runtime checking for narrowing conversions. `DirectCast(value, Type)` performs only a direct reference-type cast with no conversion logic; it is fast and appropriate when the object's runtime type is known or compatibility is guaranteed, but throws `InvalidCastException` if the cast fails. `TryCast(value, Type)` performs a reference-type cast but returns `Nothing` instead of throwing when the object is not of that type, making it suitable for safe type testing. `TryCast` works only for reference conversions, not numeric/value conversions.
- id: vbnet-convarr-02
  answer: |
    A widening conversion is implicit and safe/lossless: every source value fits in the target with no overflow or precision loss, e.g. Integer -> Long -> Double, Integer -> Object.
    A narrowing conversion may overflow, lose precision, or throw, e.g. Long -> Integer, Double -> Integer, Object -> String via CType.
    With Option Strict On: widening conversions are allowed implicitly; narrowing conversions are compile errors unless explicitly written with CType or a conversion function like CInt/CDbl/CStr. With Option Strict Off, narrowing conversions are allowed implicitly and can fail at runtime.
- id: vbnet-convarr-03
  answer: |
    VB arrays are zero-based: the first element is index `0`. In the declaration `Dim a(n) As Integer`, `n` is the upper bound, not the element count, so the array has `n + 1` elements with valid indices `0` through `n`. To resize while preserving existing elements, use `ReDim Preserve a(newUpperBound)`. `ReDim` without `Preserve` creates a new array and discards the old contents. `ReDim Preserve` can change the size of the last dimension while retaining existing elements.

- id: vbnet-convarr-04
  answer: |
    CInt, CDbl, CStr are explicit runtime conversion functions: CInt(x) converts to Integer, CDbl(x) to Double, CStr(x) to String. They parse/format values and throw InvalidCastException/OverflowException if the conversion fails.
    Use & for string concatenation because & always means concatenation in VB and converts its operands to String. + is overloaded for numeric addition: with string operands that look numeric it may perform arithmetic addition (after conversion) instead of concatenation, and with mixed types its behavior depends on conversions/Option Strict. & gives predictable string building: "Count: " & 42 & " items".
