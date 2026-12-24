- id: vbnet-syntax-01
  answer: |-
    Declare a variable with Dim, optionally with an access modifier at member level:
    Dim count As Integer = 0, or with Option Infer On: Dim count = 0 (type inferred from the initializer).
    Statements end at the end of the line; no semicolon is needed. Use a colon (:) to put multiple
    statements on one line. Continue a statement across lines with a space followed by an underscore
    (_) at the end of the line (explicit line continuation); VB also continues implicitly after
    tokens such as an opening parenthesis, comma, or binary operator.
- id: vbnet-syntax-02
  answer: |-
    Option Explicit On requires every variable to be declared before use (Off permits implicit
    undeclared Object variables). Option Strict On forbids implicit narrowing conversions and late
    binding, requiring explicit casts; Off allows both. Option Infer On lets the compiler infer a
    local variable's type from its initializer; Off types it as Object.
    Option Strict On matters because it turns silent data-loss conversions and late-bound member
    calls into compile-time errors, catching bugs early, avoiding runtime InvalidCastException /
    MissingMemberException, and enabling better performance and IntelliSense. It composes well with
    Option Infer On, since inference still produces strongly typed locals.
- id: vbnet-syntax-03
  answer: |-
    A Module is a container of Shared members only: it cannot be instantiated, cannot be inherited
    from, and its members are implicitly Shared and reachable through the module name (or directly
    within the namespace). It is the VB equivalent of a static utility class/namespace holder.
    A Class is a reference type that can be instantiated with New, holds instance state and
    instance members as well as Shared members, and supports inheritance, interfaces, constructors,
    and polymorphism.
- id: vbnet-syntax-04
  answer: |-
    A Sub performs work and returns no value (it can exit early with a bare Return). A Function
    returns a value of its declared type:
    Function Add(a As Integer, b As Integer) As Integer
        Return a + b
    End Function
    A Function can return either with Return expression or with the legacy form of assigning its
    own name (Add = a + b), after which control exits the function.
- id: vbnet-props-01
  answer: |-
    An auto-implemented property is declared in one line, e.g. Public Property Name As String,
    and the compiler generates a hidden private backing field plus trivial Get and Set accessors.
    A full property declares its own backing field and explicit Get/Set (or Set only) blocks,
    allowing validation, computed values, side effects such as property-change notification,
    lazy initialization, or different access modifiers on the accessors.
- id: vbnet-props-02
  answer: |-
    The compiler-generated backing field is named _PropertyName (for example, _Name for Property
    Name); it is hidden and cannot be referenced directly in source code. Initialize an
    auto-property with a default value inline at declaration:
    Public Property Name As String = "unknown"
    A ReadOnly auto-property can also be assigned in the containing type's constructor.
- id: vbnet-props-03
  answer: |-
    ReadOnly exposes only a Get accessor; WriteOnly exposes only a Set accessor (with an implicit
    value parameter):
    Public ReadOnly Property Id As Integer
        Get
            Return _id
        End Get
    End Property
    Public WriteOnly Property Password As String
        Set(value As String)
            _pwd = value
        End Set
    End Property
    Modern VB (VB 14 onward) supports ReadOnly auto-implemented properties, initialized at
    declaration or in the constructor. WriteOnly auto-implemented properties are not supported;
    you must write a full property with an explicit Set block.
- id: vbnet-props-04
  answer: |-
    A default property is marked with the Default keyword and lets you index an object directly,
    e.g. obj(3) instead of obj.Item(3) (the basis of VB indexers). Constraints: it must take at
    least one parameter, cannot be Shared, and a type can have only one default property
    (overloads of that same property name are allowed). It is typically named Item, though the
    name is arbitrary when accessed via default syntax.
- id: vbnet-null-01
  answer: |-
    Nothing represents the default (zero-initialized / uninitialized) value of a type, not a
    universal null pointer. For reference types it is a null reference: the variable points to no
    object, and dereferencing it throws NullReferenceException. For value types Nothing is
    converted to the type's default value, so Dim i As Integer = Nothing yields 0 (False for
    Boolean, DateTime.MinValue for Date, etc.), not a null state. For Nullable(Of T), Nothing
    means HasValue is False.
- id: vbnet-null-02
  answer: |-
    Declare with Nullable(Of T) or shorthand T?:
    Dim n As Integer? = Nothing  ' or Dim n As Nullable(Of Integer)
    Check with n.HasValue (or n Is Nothing), and read with n.Value only when HasValue is True
    (otherwise .Value throws InvalidOperationException). Safe alternatives: n.GetValueOrDefault(),
    n.GetValueOrDefault(0), or the null-coalescing operator If(n, 0).
- id: vbnet-null-03
  answer: |-
    If has two forms: If(a, b) is null-coalescing, returning a when a is not Nothing and b
    otherwise; If(condition, b, c) is a short-circuiting ternary conditional that evaluates only
    the chosen branch. Both forms are type-safe and infer a concrete result type.
    IIf(condition, b, c) is a legacy function that returns Object and always evaluates both b
    and c, so an untaken branch can throw (for example, dereferencing Nothing) or cause side
    effects. If is preferred for its short-circuiting, compile-time typing (important with
    Option Strict On), and built-in null-coalescing form.
- id: vbnet-null-04
  answer: |-
    = Nothing invokes the equality operator, which can be overloaded by the type (so it may test
    value equality rather than nullness), and for value types compares against the default value
    (x = Nothing is x = 0 for Integer). Is Nothing and IsNot Nothing test reference identity
    directly, cannot be overloaded, and are the idiomatic, unambiguous way to check for a null
    reference (and to check whether a Nullable(Of T) has no value).
- id: vbnet-errors-01
  answer: |-
    Try
        ' code that may throw
    Catch ex As SpecificException
        ' handle specific exception
    Catch ex As Exception
        ' handle remaining exceptions
    Finally
        ' cleanup
    End Try
    Catch blocks are tested in order, so put most specific types first; Try/Finally without any
    Catch is also legal, as is more than one Catch. The Finally block runs whenever control leaves
    the Try statement: after normal completion, after a handled exception, or while an unhandled
    exception propagates outward, making it the reliable place for resource cleanup.
- id: vbnet-errors-02
  answer: |-
    Catch ex As Exception When condition attaches a Boolean filter to the Catch clause. The
    filter is evaluated before the handler is entered; if it is False, the exception is not
    caught here and continues to later Catch blocks or up the call stack, with the stack
    unwind and Finally blocks not yet performed for that frame. This lets you handle only
    exceptions you can actually deal with, leaving all others to propagate with their original
    stack trace intact, instead of catching broadly and rethrowing (which can reset the stack
    trace and interfere with debugging and outer handlers).
- id: vbnet-errors-03
  answer: |-
    A bare Throw rethrows the exception currently being handled and preserves its original stack
    trace and origin. Throw ex throws the same exception object anew from this location, resetting
    the stack trace to the Catch block and losing where the error originally occurred. Use bare
    Throw for rethrowing; to add context, wrap with Throw New CustomException("...", ex) so the
    original exception remains as InnerException.
- id: vbnet-errors-04
  answer: |-
    Legacy (unstructured) handling uses On Error GoTo label, On Error Resume Next, Resume /
    Resume Next, and the global Err object (Err.Number, Err.Description, Err.Clear, Err.Raise),
    inherited from VB6. It relies on jump labels and shared mutable error state, is awkward to
    nest or compose, and makes it easy to accidentally swallow errors. Structured Try/Catch/Finally
    is CLR-based: typed exception hierarchy, ordered specific catches, exception filters,
    guaranteed cleanup in Finally, preserved stack traces, and clean interaction with .NET
    libraries. On Error is still supported for compatibility but is discouraged in modern VB.
- id: vbnet-linq-01
  answer: |-
    Dim query = From item In items
                Where item.Price > 10
                Select item.Name, item.Price
    Keywords: From ... In introduces the data source and range variable; Where filters; Select
    projects. Other common clauses include Order By, Let, Distinct, Take, Skip, and Join. The
    query compiles to standard LINQ method calls (e.g. Where and Select) over IEnumerable(Of T)
    or IQueryable(Of T).
- id: vbnet-linq-02
  answer: |-
    Dim summary = From item In items
                  Group By category = item.Category
                  Into Group, Total = Sum(item.Price), Count()
    Group By groups elements by a key expression; Into names the resulting group (Group) and/or
    computes aggregates over each group using Count, Sum, Average, Min, Max, or a custom
    aggregation. The result is an enumerable of grouped records (or IGrouping(Of TKey, TElement)
    when only Group is projected), with each group's key and its aggregates.
- id: vbnet-linq-03
  answer: |-
    Aggregate is the query clause that reduces a sequence to a single scalar result, corresponding
    to Sum, Count, Average, Min, Max, or a custom accumulator:
    Dim total = Aggregate n In numbers Into Sum(n)
    Dim total2 = Aggregate n In numbers Into Total = Sum(n)
    From starts a query over a source and introduces range variables, producing a sequence that
    subsequent clauses can filter, order, and project. Aggregate is terminal: it produces one
    value rather than a sequence, so it must be the final clause.
- id: vbnet-linq-04
  answer: |-
    Deferred (lazy) execution means constructing a LINQ query only builds the query definition;
    the source is not enumerated until the result is iterated. Each iteration re-evaluates the
    query, so changes to the source or captured variables between definition and enumeration can
    change the results. Force immediate execution by materializing or consuming it: .ToList(),
    .ToArray(), .ToDictionary(), .Count(), .First()/.Single(), .Sum(), a For Each loop, or an
    Aggregate clause.
- id: vbnet-events-01
  answer: |-
    Declare a member field with WithEvents, e.g. Private WithEvents button1 As Button, and attach
    a handler using the Handles clause on the method:
    Private Sub button1_Click(sender As Object, e As EventArgs) Handles button1.Click
    End Sub
    WithEvents tells the compiler that events of that variable may be handled declaratively;
    Handles subscribes the method (whose signature must match the event's delegate) to one or more
    comma-separated events of WithEvents variables or Me events. The compiler emits the
    AddHandler/RemoveHandler wiring automatically.
- id: vbnet-events-02
  answer: |-
    AddHandler eventSource.EventName, AddressOf HandlerMethod subscribes a delegate to an event
    at runtime; RemoveHandler eventSource.EventName, AddressOf HandlerMethod unsubscribes it.
    AddressOf produces a delegate pointing to the named method, matching the event's delegate
    signature. Use these instead of Handles when the event source is a local variable, created
    dynamically, stored in a collection, subscribed only under some condition, is a Shared event,
    or must be explicitly detached to prevent memory leaks.
- id: vbnet-events-03
  answer: |-
    Declare an event on the class and raise it:
    Public Event ThresholdExceeded(sender As Object, e As ThresholdEventArgs)
    ...
    RaiseEvent ThresholdExceeded(Me, New ThresholdEventArgs(value))
    Handlers with a matching signature subscribe via Handles or AddHandler and receive the
    arguments passed to RaiseEvent, conventionally sender (the raising object, usually Me) and an
    EventArgs-derived object carrying event data. VB auto-generates the delegate for Event
    declarations; alternatively, Custom Event with AddHandler/RemoveHandler/RaiseEvent blocks lets
    you store and invoke the handler delegate yourself.
- id: vbnet-events-04
  answer: |-
    Choose WithEvents/Handles for known, long-lived sources such as designer-created controls: it
    is declarative, compile-time checked, concise, and automatically wired and unwired. Choose
    AddHandler/RemoveHandler for dynamic or local sources, collections of sources, conditional
    subscriptions, Shared events, or when you must detach handlers explicitly to avoid keeping
    objects alive (memory leaks). The two mechanisms compile to the same underlying delegate
    subscription.
- id: vbnet-oop-01
  answer: |-
    Inherits derives a class from a base class, giving it the base's accessible members and
    enabling overriding and polymorphism. Implements declares that a class provides the members of
    an interface, which the class must implement either implicitly by matching names/signatures or
    explicitly with Implements Interface.Member. A class can have at most one Inherits (VB has
    single class inheritance; without Inherits it implicitly inherits System.Object) but can
    list multiple comma-separated interfaces in Implements.
- id: vbnet-oop-02
  answer: |-
    Overridable marks a base-class member that derived classes may override. Overrides redefines
    an Overridable or MustOverride member in a derived class with the same signature. MustOverride
    declares a member with no implementation that every concrete derived class must override; it
    is allowed only in a MustInherit class. MustInherit marks an abstract class that cannot be
    instantiated directly and can contain MustOverride members. NotOverridable on an Overrides
    member stops further overriding in subclasses (overridden members are otherwise overridable
    by default); non-Overridable members are not overridable at all. Shadows hides by name rather
    than participating in virtual dispatch.
- id: vbnet-oop-03
  answer: |-
    Shared marks a member that belongs to the type itself: a single copy exists for all instances
    and it exists even if no object was created. An instance (non-Shared) member belongs to each
    object and can access Me and other instance state; a Shared member cannot reference instance
    members directly. Access a Shared member through the type name, e.g. Math.Abs(...),
    MyClass.SharedMethod(), or ClassName.SharedField (accessing it via an instance is discouraged
    and can produce a warning).
- id: vbnet-oop-04
  answer: |-
    Me refers to the current instance and uses virtual dispatch: calling an Overridable member
    through Me invokes the runtime type's override. MyBase refers to the base-class portion of
    the current instance, used to call a base implementation from an override
    (MyBase.SomeMethod()); it cannot invoke MustOverride members. MyClass refers to the current
    instance but suppresses virtual dispatch for Overridable members. MyClass differs from Me
    when the object's runtime type is a derived class that overrides an Overridable member:
    Me.M() calls the derived override, while MyClass.M() calls the implementation in the class
    where the code is written.
- id: vbnet-convarr-01
  answer: |-
    CType(expr, T) performs any valid widening or narrowing conversion, including numeric,
    boxing, and user-defined conversion operators; it throws if the conversion fails.
    DirectCast(expr, T) permits only reference/interface inheritance conversions (upcast or
    downcast), with no numeric or user-defined conversions; it is stricter and faster, throwing
    InvalidCastException when incompatible. TryCast(expr, T) does the same compatibility check
    as DirectCast but returns Nothing on failure instead of throwing, and requires a reference or
    nullable target type. Use CType when conversion operators or primitive conversions are needed,
    DirectCast when you know the runtime type is in the inheritance chain, and TryCast when the
    cast may legitimately fail.
- id: vbnet-convarr-02
  answer: |-
    A widening conversion always succeeds and loses no data (Integer to Long, derived class to
    base class); the compiler allows it implicitly even with Option Strict On. A narrowing
    conversion can lose precision/data or fail at runtime (Long to Integer, base to derived,
    String to Integer); with Option Strict On it must be explicit via CType/CInt/DirectCast
    etc., while Option Strict Off permits it implicitly (risking silent bugs and late binding).
- id: vbnet-convarr-03
  answer: |-
    VB arrays are 0-based by default, though you can declare custom bounds with
    Dim a(1 To 10) As Integer. In Dim a(n) As Integer, n is the upper bound, not the length, so
    the array has n + 1 elements indexed 0 through n. Resize while keeping contents with
    ReDim Preserve a(newUpperBound) (for multidimensional arrays, Preserve only allows changing
    the last dimension's bound); plain ReDim discards existing contents. Array.Resize(arr, size)
    is another option.
- id: vbnet-convarr-04
  answer: |-
    CInt, CStr, CDbl (along with CBool, CLng, CDec, CDate, etc.) are built-in conversion
    functions that convert an expression to the named primitive type; they perform narrowing,
    culture-aware conversions (CInt rounds to Integer) and throw InvalidCastException or
    OverflowException on bad input. Use & rather than + for string concatenation because + is
    overloaded for both numeric addition and string concatenation: with Object operands or
    Option Strict Off, "1" + 2 can be treated as arithmetic, whereas & always coerces both
    operands to String and concatenates.
