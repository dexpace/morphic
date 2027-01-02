# Swift

A [Multiplatform](multiplatform.md) SDK reaches iOS through the Objective-C export, which shapes
these rules. Each adds to what Kotlin/JVM's documents state, and binds a Multiplatform SDK alone.

## Exported declarations

- A sealed interface is not exhaustive in a Swift `switch`, so Swift callers need a `default` arm,
  and the generated docs say so.
- A name the export would mangle, or a Swift caller could not reach — a member `NSObject` gives
  every exported class (below), a method or an enum entry in the `alloc`, `copy`, `init`,
  `mutableCopy` or `new` method family, a Swift keyword, a name another declaration exports — gets
  an explicit Objective-C and Swift name from the target's [naming](../../refine/naming.md)
  (`@ObjCName`), so the Swift name is the target's choice rather than the exporter's. That name is
  the Kotlin name with the escape's trailing underscore ([the escape](naming.md#the-escape)),
  `zone_`, and for a method family the Kotlin name behind its role's leading word ([leading
  words](../../refine/naming.md#an-identifier-its-role-cannot-begin-with-takes-a-leading-word)),
  `callCopy()` and an entry `valueCopy`: Objective-C reads a family from how a selector begins, so
  an underscore leaves the name in it, and Kotlin/Native 2.4.0 exported a method named or given
  `copy_` as `doCopy_` and an entry given `copy_` as `theCopy_`. An entry's own trailing underscore
  the export drops as it splits the name at each `_` (below), `COPY_` exporting as `theCopy` and
  `ZONE_` as `zone`, which Swift read as `NSObject`'s, so an entry's escape reaches Swift only as an
  explicit name, which keeps the underscore, `load_`. `@ObjCName` is experimental in Kotlin 2.4.0,
  and a file using it without an opt-in fails to compile, so each such file opts in with
  `@file:OptIn(ExperimentalObjCName::class)`. No caller inherits that, and no signature carries it
  ([the language floor](multiplatform.md#the-language-floor)). `@ObjCName` takes ASCII letters,
  digits and `_` alone, a digit never first, in its name and its Swift name alike (Kotlin/Native
  2.4.0's `FirNativeObjCNameChecker`; `'@ObjCName' contains illegal characters`), so an explicit
  name for a declaration whose name holds a character past ASCII is written in ASCII (below).
- Every exported class extends `NSObject`, so a Swift caller sees `NSObject`'s members beside the
  class's own, and a member named as one is hidden by it, replaces it or breaks the header. Measured
  with Kotlin/Native 2.4.0 and Swift 6.2.3 against the macOS 26.2 SDK, a property, a method, a
  `suspend` method and an enum entry were named for each selector of the table below, up to its
  first colon, and for the Swift name, before its parameters, of each member or requirement the
  symbol graphs it is read from give `NSObject` and its protocol, and a method of one parameter for
  each one-parameter selector of the table, split at each word. A property or a method `dealloc`
  left a header no module builds from
  (`dealloc return type must be correctly specified as 'void' under ARC`), so no Swift file
  importing the framework compiled. A property `zone`, `copy`, `isProxy`, `retainCount` or
  `finalize` read as `NSObject`'s method, as `accessibilityIsIgnored` and `awakeFromNib` did in a
  file importing AppKit, and `description` and `self` as the object's own; `hash`, `hashValue` and
  `superclass` were ambiguous, and `class`, `retain`, `release` and `autorelease` unavailable. A
  method `mutableCopy` called `NSObject`'s and crashed (`unrecognized selector`), while one named
  `zone` compiled under `NSObject`'s own selector, replacing it for whatever else calls it. An enum
  entry named for a parameterless instance selector read as that member or not at all, `zone` and
  `description` among them (`instance member 'hash' cannot be used on type`), and one named for a
  class selector as the class's member or not at all, `load`, `initialize` and `version` among them.
  Three macOS declares read as the entry: `accessInstanceVariablesDirectly`, whose getter replaced
  the class's selector for whatever else calls it, and AppKit's `commitEditing` and
  `discardEditing`, with nothing replaced, which the rule names with the rest, since nothing the
  commands read tells them from `accessibilityIsIgnored`, deprecated as they are, whose entry read
  as AppKit's. No selector backs `hashValue`: an entry `HASH_VALUE` read as the entry and a method
  `hashValue()` as the model's, beside an instance's `hashValue`, so both keep their names. A method
  whose selector the export formed as one of theirs, `responds(toSelector:)` or
  `perform(selector:)`, was imported under `NSObject`'s Swift name
  (`incorrect argument label in call (have 'toSelector:', expected 'to:')`), and one formed as
  `setValuesForKeysWithDictionary:` left a header no module builds from
  (`'swift_name' and 'swift_name' attributes are not compatible`). So the target holds a table of
  the options version, read by the commands below from Foundation and the UI framework of each Apple
  platform the target builds a framework for, AppKit at the macOS 26.2 SDK and UIKit at the iOS 26.2
  one, one table for every platform, as the Swift type names are ([below](#reserved-names)): each
  selector `NSObject`, a category of it or its protocol declares, the class's or an instance's,
  which the first command lists; the members taking no parameter that Swift's own declarations add,
  which the last lists, `hashValue` alone at those SDKs; and `new`, which the export renames in a
  property too. A framework a caller imports by choice beyond those may declare a category of
  `NSObject` too, and the table leaves its members out: a member cannot be qualified by its module
  as a type can (`value of type 'Model' has no member 'Probe'`), and the set of them is open. A
  property, or a parameterless method that is not `suspend`, takes an explicit name where its name
  is a parameterless instance selector of the table, and a property where it is one of those members
  too; an enum entry where its Swift name is a parameterless selector of the table, the class's or
  an instance's, or one the export gives every enum class beside its entries, `entries`, `values` or
  `companion`; and a method with parameters where the selector the export forms for it, its name,
  its first parameter's capitalized and each later parameter's, is in the table, which a `suspend`
  method's, ending in `completionHandler:`, never is. With such names a member of each kind above
  was reached, and `hash`, `copy()` and `responds(to:)` still answered as `NSObject`'s. The
  selectors the macOS SDK lacks, UIKit's, were compiled against the iOS SDK and not run: an entry
  named for each parameterless one failed to compile where a Swift file bound it as the entry, as a
  property `accessibilityActivate` did bound as its own type, and every member compiled under the
  name the rule gives it. Entries `ENTRIES`, `VALUES` and `COMPANION` exported as `entries`,
  `values` and `companion`, moving the enum's own list to `entries_` and `values_()` and taking the
  accessor `companion` from its companion object, so an entry a revision added would change what
  `Status.entries` reads; with those entries given `entries_`, `values_` and `companion_` the enum
  kept its own, and entries `NAME`, `ORDINAL` and `COMPARE_TO` kept their names beside an instance's
  `name`, `ordinal` and `compareTo(other:)`, a Swift caller reaching both. Comparing a property with
  every name of the table instead would rename `version`, a class method's name alone, and `value`,
  the first piece of `valueForKey:`, which a Swift caller read as written. Naming only what the
  export itself renames, `description` and `hash`, as this rule once did, left the rest. On the
  golden spec the rule gives 782 properties of its models an explicit name, 742 `description`, 14
  `className`, 9 `class`, 9 `hash`, 5 `zone`, 2 `self` and 1 `copy`, and, were each of its enums an
  `enum class`, as with `OpenEnums` off, 80 enum entries, 20 `load`, 19 `copy` and 12 `zone` among
  them, none of its 32,915 named `entries`, `values` or `companion`; under the default every one of
  its enums is open, a class whose members are constants of its companion, which meet no member of
  the table, so no entry is renamed there, and no operation's method, none of these for a selector
  the UI frameworks add, while its 847 properties `value` and 98 `version` keep their names; 10 of
  its parameters are named `description` or `hash`, and take one wherever a request type holds them
  as a property (spec @bc6fad24, morphic @fa253fe19, each name its words in camel case). T-19 holds
  it.

  ```sh
  selectors() { # an SDK and its UI framework, whose umbrella header imports Foundation's
    echo "#import <$2/$2.h>" |
      xcrun --sdk "$1" clang -x objective-c -fsyntax-only -Xclang -ast-dump=json - | jq -r '.inner[]
      | select((.kind == "ObjCInterfaceDecl" or .kind == "ObjCProtocolDecl") and .name == "NSObject"
          or .kind == "ObjCCategoryDecl" and .interface.name == "NSObject")
      | .inner[]? | select(.kind == "ObjCMethodDecl")
      | (if .instance then "-" else "+" end) + .name'
  }
  { selectors macosx AppKit; selectors iphoneos UIKit; } | sort -u
  graphs() { # an SDK, its target and its UI framework
    mkdir -p "sg/$1" && for m in Foundation ObjectiveC "$3"; do
      xcrun swift symbolgraph-extract -module-name "$m" -target "$2" \
        -sdk "$(xcrun --sdk "$1" --show-sdk-path)" -output-dir "sg/$1"
    done
  }
  graphs macosx arm64-apple-macosx26.2 AppKit; graphs iphoneos arm64-apple-ios26.2 UIKit
  jq -r '(.symbols | map({key: .identifier.precise, value: .}) | from_entries) as $s
    | .relationships[] | select(.kind == "memberOf" and .target == "c:objc(cs)NSObject")
    | $s[.source] | select(. != null and (.identifier.precise | startswith("c:") | not))
    | select(.kind.identifier | test("\\.(property|method)$")) | .names.title
    | select(test(":") | not)' sg/*/*.json | sort -u
  ```
- The export renames an enum entry in camel case, splitting it at each `_`, so it loses a break
  letter case cannot mark
  ([naming](../../refine/naming.md#a-break-letter-case-cannot-mark-takes-an-underscore)): measured
  with Kotlin 2.4.0, entries `VALUE_1_0` and `VALUE_10` both became `value10`, the one the class
  declares second taking a trailing `_`, so which value a Swift caller's `value10` named followed
  their order. An entry whose words hold such a break takes an explicit name, its words cased as a
  camel role cases them, and with one `VALUE_1_0` exported as `value1_0` beside `VALUE_10`'s
  `value10`. Entries `A_日本` and `A日本` exported as `a日本` and `a日本_`, the second in declaration order
  taking the `_`, and with `A_日本`'s explicit name, which is in ASCII (below), as `a_u65e5u672c` and
  `a日本`.
- A declaration reaches Swift by its Objective-C name wherever the `swift_name` the export writes
  for it would hold a character past ASCII, in or out of backticks, since clang drops that
  attribute: in the declaration's own name
  (`'swift_name' attribute has invalid identifier for the base name`), in a parameter's
  (`for the parameter name`) or in the name of a class it is nested in (`for the context name`).
  Measured with Kotlin 2.4.0 and Swift 6.2.3, a class `A日本` was `ProbeA日本` in Swift, `A日本()` failing
  (`cannot find 'A日本' in scope`), the `Builder` it nests `ProbeA日本Builder`, and a class `Inनाम`
  nested in an ASCII `Outer` `ProbeOuterInनाम`, none keeping its nesting; a property `名前` and an
  enum entry kept their names, and a constructor its labels; and an ASCII class kept its Swift name
  beside a member `café`. For a class, a property and an entry that Objective-C name is the Swift
  name, which the target reads as the export forms it, and resolves in the namespace every unit
  shares (below).
- A method whose name or a parameter's is past ASCII has a selector the export forms, the method's
  name, its first parameter's capitalized and each later parameter's, and a Swift name Swift derives
  from the selector by rules of its own. Measured so, `取得(値:数:)` was `取得値(_:数:)`, so `取得(値: 1)`
  failed, an ASCII `fetch(id:名前:)` was `fetchId(_:名前:)`, a builder's `名前(value:)` `名前Value(_:)`, and
  a first piece holding a preposition was split at it, `listBy(id:名前:)` becoming `list(byId:名前:)`.
  So the target fixes such a method's selector and states no Swift name for it: T-54 holds the
  selector, and reads the name a Swift caller writes from the framework it builds. A parameter keeps
  its name as its label, and an ASCII method's Swift name moves when it gains a parameter past
  ASCII, as it does on any new parameter, a default argument not reaching Swift (below).
- A declaration past ASCII that takes an explicit name by a rule here takes one in ASCII, the
  identifier its role renders with each character past ASCII written as Go writes one it cannot
  hold, `u` and its code point in lowercase hex
  ([naming](../../refine/naming.md#a-character-a-target-cannot-write-is-written-by-its-name)). So
  does one whose exported name would hold U+2E2F, which no header can: `@ObjCName("Au2e2f")` on a
  class `Aⸯ` built a module a Swift file called (`Au2e2f()`). Giving every declaration past ASCII an
  explicit ASCII name was not taken: it writes each such name in code points, `u540du524d` for `名前`,
  where the export's names read as the spec's. Nor was giving one to each parameter past ASCII,
  though it kept a method its Swift name (`fetch2(id:u540du524d:)` under `@ObjCName("u540du524d")`):
  a caller would read a label in code points beside a property in the spec's script, and a method
  named past ASCII would still be Swift's to name. Nor was writing those characters by name in the
  Kotlin name, which would cost a JVM caller the spec's name for Swift's sake.
- The export drops a declaration's package and joins a nested one's name to its outer's, so every
  unit's declarations, nested ones among them, share one namespace, and of two that share a name it
  appends `_` to one. Measured with Kotlin 2.4.0, within one module and across modules the framework
  exports, the runtime's `ApiException` in `p.runtime` exported as `ApiException_` beside a model
  `p.accounts.ApiException`; a model `PetDog` as `PetDog_` beside the class `Dog` that a sealed
  interface `Pet` nests, which Swift calls `PetDog` too; and a model `UserBuilder` as `UserBuilder_`
  in Objective-C beside `User.Builder`, whose Swift name keeps its nesting while every name in it is
  ASCII (above). Two declarations collide there when their exported names do, whichever units and
  types hold them, and a name the target declares is reserved there in every unit, as it exports
  ([below](#reserved-names)). An escape in one scope can meet one in another there: the runtime's
  `@ObjCName("Duration_") class Duration` beside a spec class `Duration_`, the escape of a type
  `Duration` in its unit, exported the two as `Duration_` and `Duration__` when the runtime's
  package sorted first and the other way round when it sorted last, moving the runtime's own Swift
  name. With the spec class given `Duration__`, and a second unit's `Duration__2`, each kept the
  name it was given in both orders, and a Swift caller built each beside Swift's own `Duration`.
- A Swift caller has Swift's standard library and Foundation in scope beside the framework, and the
  export renames neither side. Measured with Kotlin 2.4.0 and Swift 6.2.3, a framework class named
  `Optional`, `Result` or `Duration` shadowed Swift's own in a caller's file
  (`cannot specialize non-generic type 'Optional'`, `type 'Duration' has no member 'seconds'`), and
  one named `Decimal`, `Date`, `Data` or `URL` made the name ambiguous with Foundation's
  (`'Decimal' is ambiguous for type lookup in this context`), so importing the SDK broke code that
  never touched it. A declaration whose Swift name would be one of theirs takes an explicit one, the
  runtime's `Optional`, `Duration` and `Decimal` among them. A caller settles an ambiguity by naming
  the module (`Probe.Image`, `SwiftUI.Image`), which fails once a type takes the module's name: a
  class `Probe` in the framework `Probe` turned `Probe.Client()` into
  `type 'Probe' has no member 'Client'`, and a class `Foundation` turned `Foundation.Date` into
  `'Date' is not a member type of class 'Probe.Foundation'`. So the framework's own name, `Swift`
  and `Foundation` are reserved too, while a module a caller imports by choice is left to
  qualification: a SwiftUI file's `let i: Image` was ambiguous, and `SwiftUI.Image` and
  `Probe.Image` were not ([below](#reserved-names)).
- The export names classes of its own after the framework, `ProbeBase` and `ProbeNumber` in
  Objective-C for a framework `Probe`, and boxes each Kotlin number in one (`KotlinInt` in Swift).
  Measured with Kotlin 2.4.0, a spec class `Base`, `MutableSet` or `MutableDictionary` was renamed
  beside them (`ProbeBase_`), but one named `Number` or a boxed number's, `Int`, `Double` or `ULong`
  among them, took the same Objective-C name, and the framework failed to link (`Linking globals
  named 'OBJC_METACLASS_$_ProbeNumber': symbol multiply defined!`). With an explicit `@ObjCName` it
  linked, so each of these names is reserved ([below](#reserved-names)).
- The export gives a value class no declaration, so no type an SDK exposes is one
  ([below](#no-value-class)).
- The export's own classes take `Kotlin` before their names in Swift (`KotlinBase`, `KotlinInt`),
  and each class, object and interface of the standard library the framework reaches takes it in
  both languages (`ProbeKotlinThrowable`, `KotlinThrowable` in Swift), a nested one's name joined to
  its outer's (`KotlinEnumCompanion`). Measured with Kotlin 2.4.0 and Swift 6.2.3, a spec class
  `KotlinInt` linked, and a caller's `let b: KotlinInt? = Client().boxed()`, of a function returning
  `Int?`, failed (`'KotlinInt' is ambiguous for type lookup in this context`). With a spec class
  `KotlinThrowable` the export named the standard library's class `KotlinThrowable_`, so a caller's
  `e.kotlinException as? KotlinThrowable` was `nil` for an exception the SDK threw, and with
  `@ObjCName("KotlinThrowable_")` on the spec's class the standard library's kept its name and the
  cast matched. A spec class `KotlinEnum` kept its name until the SDK declared an enum, which
  brought the standard library's `KotlinEnum`, `KotlinEnumCompanion`, `KotlinComparable`,
  `KotlinArray` and `KotlinIterator` in and renamed the spec's `KotlinEnum_`, and once a function
  returned the spec's class the standard library's became `KotlinEnum_` instead. The standard
  library's interfaces and objects meet spec names the same way: beside an enum `Color`, a spec
  class `KotlinComparable` became `KotlinComparable_` in Swift, and once a function returned the
  class the export named the interface `KotlinComparable_` instead, so a caller's
  `let c: any KotlinComparable = Client().color()` failed (`cannot convert value of type 'Color' to
  specified type 'KotlinComparable'`); a spec class `KotlinUnit` became `KotlinUnit_` beside the
  object `Unit` that a `List<Unit>` reached. So the name the export declares for each class of its
  own and each public class, object and interface of the standard library is reserved, not only
  those the framework reaches, which a declaration the spec adds can grow
  ([below](#reserved-names)).
- Default arguments do not reach Swift, which is one reason models and request types are built
  through a builder rather than a constructor with defaults. A stream method's `onHeaders` is the
  one a Swift caller meets: Kotlin/Native 2.4.0 exports `tailMetricsStream(onHeaders:)`, and a call
  without the block fails to compile (`missing argument for parameter 'onHeaders'`), so a caller
  reading no header passes an empty one ([streams](operations.md#streams)).
- An exception reaches Swift only as `@Throws` declares it: any other terminates the app, and a
  `suspend` function with no `@Throws` propagates cancellation alone. So every operation carries
  `@Throws(SdkException::class, CancellationException::class)`, the root of every exception the
  runtime throws at a caller ([failures](errors.md#how-a-failure-reaches-its-caller)), and a Swift
  caller receives an `NSError` holding the exception, and reads its `failure` or `response`. The
  builder's `build()`, `withOptions`, a `Duration`'s `parse` and `toMilliseconds`
  ([durations](multiplatform.md#durations)) and a receiver's parse method ([below](#a-receiver))
  carry `@Throws(SdkException::class)` for the same reason, and every other `suspend` function of
  the runtime that can fail carries the operations' pair, a `BinaryResponse`'s `read` and `bytes`
  and a poller's `poll` and `pollUntilDone` among them. A `Flow`'s `collect` is
  `kotlinx.coroutines`' own and declares none, so a page or a frame that fails would end the app: a
  Swift caller reads a pager and a stream through the runtime's `FlowReader(flow)`, whose `next()`
  returns an element or null and carries the pair too. Neither was run. A list of classes in the
  root's place leaves each it does not name ending the caller's process: under
  `@Throws(ApiException::class, OtherResponseException::class, CancellationException::class)` a
  refused connection and a body that did not decode each did, as a receiver's decode failure did
  under `@Throws(InboundException::class)`, and under the root the caller caught each, and a client
  refused by `build()` and by `withOptions` (Kotlin/Native 2.4.0). Kotlin/JVM declares none, since a
  Java caller loses by one ([failures](errors.md#how-a-failure-reaches-its-caller)).
- `@Deprecated` reaches Swift as `__attribute__((deprecated("…")))` holding its message alone, so a
  Swift caller is shown the message as written and no `ReplaceWith`, which is why the message names
  each replacement in plain text ([deprecations](../../refine/deprecation.md)). Kotlin/Native 2.4.0
  writes it on a function, a property and a class's initializers alone: a Swift caller naming a
  deprecated class as a type, or an enum entry, which the header marks nowhere, is shown nothing. So
  the framework is built with `-Xexport-kdoc`, which writes a class's KDoc, its deprecation's text
  among it, above it in the header, the documentation a Swift caller's tools read, and an enum's
  KDoc names each deprecated entry with its text, since Kotlin/Native 2.4.0 exports no entry's KDoc.
  A `@RequiresOptIn` annotation does not reach Swift at all ([stability](operations.md#stability)).
- An alias has no place in the header: a framework declaring `typealias UserCreate = User` named the
  class alone, a function taking the alias taking the class, so a Swift caller names `User` until
  `UserCreate` is a class ([a shape that is an alias](models.md#a-shape-that-is-an-alias)).
- A function or a property at a file's top level gives the header a class named for the file, and
  one class for every unit's file of that name: two units' `Kind.kt`, each declaring
  `const val KIND`, gave one class `KindKt` holding `KIND` and `KIND_`, the second the constant of
  the unit whose package sorts last, so a unit added could rename a shipped constant. No file
  holding the spec's declarations declares either: a factory is a companion's member, and a
  literal's constant a member of its `object`, which a Swift caller read as `Kind.shared.VALUE` in
  both orders of the units (Kotlin/Native 2.4.0).
- `Bytes` ([types](types.md#bytes)) reaches Swift with the same `==` and `hash`, so it keys a
  `Dictionary`, where a `KotlinByteArray` compares by identity as it does in Kotlin (Kotlin/Native
  2.4.0, Swift 6.2). A list of name and value pairs in a [request
  type](operations.md#the-request-type) is an array of `KotlinPair`, whose `first` and `second` are
  optionals.
- `validate()` returns its failures, since throwing them would reach a Swift caller only through
  `@Throws`. A Swift caller read `nesting` from the list returned.
- An exception's message is its status for Swift too: with none, `localizedDescription` named no
  status. A failure's `description`, `String(reflecting:)` and `dump` showed none of its headers or
  body ([what a failure prints](errors.md#what-a-failure-prints)). A Swift caller holds no `KClass`
  to hand `body(type)`, so it reads `failure.body` and casts it.

## Reserved names

Beside what [Kotlin reserves](naming.md#reserved-names), whose table of default imports holds
Kotlin/Native's too, `Platform` among them:

- **In the Objective-C namespace every unit's declarations share**, a nested one's name joined to
  its outer's (above): each name the target declares, the runtime's among them, in every unit, bar
  `AlphaApi`, `BetaApi` and `InternalSdkApi`, annotation classes Kotlin/Native 2.4.0 leaves out of
  the header, each as it exports, which for one taking an explicit name is that name, the runtime's
  `Duration` reserved as `Duration_`; the joined name of each public class the target nests in a
  type, such as `UserBuilder` and `UserCompanion` beside a model `User` and `PaymentUnknown` beside
  a union `Payment`; and the names the export gives classes of its own, `Base`, `MutableSet`,
  `MutableDictionary`, `Number` and each boxed number's, such as `Int`, `Double` and `ULong`. A spec
  declaration whose exported name meets one takes the escape on that name, so a type `Duration`,
  already `Duration_` in Kotlin, exports as `Duration__`.
- **Among the Swift names a caller sees**: every type name Swift's standard library and Foundation
  declare, which a Swift caller has in scope, a table of the options version, the target's own names
  included, so the runtime's `Optional`, `Duration` and `Decimal` take Swift names of their own;
  every name the export declares for a class of its own or a public class, object or interface of
  the standard library, `Kotlin` before its name joined to its outer's (`KotlinInt`,
  `KotlinThrowable`, `KotlinEnumCompanion`), all of them rather than only those the framework
  reaches, another table of the options version, so that adding a declaration moves no Swift name;
  and the framework's own name, `Swift` and `Foundation`, which a caller writes to qualify a name
  (`Probe.Client`). A module a caller imports by choice, such as SwiftUI, reserves nothing.
- **A member's**: each member `NSObject` and its protocol give every exported class, compared with a
  property's, a method's and an enum entry's exported name as above, and for an enum entry the
  members the export gives every enum class beside its entries, `entries`, `values` and `companion`.

A declaration or a member that meets one of these keeps its Kotlin name and takes an explicit
Objective-C and Swift name, so no Kotlin name moves for Swift's sake. An explicit name takes the
escape's underscore too, bar one in an Objective-C method family.

## A receiver

Each parse method of a [receiver](operations.md#operations-the-api-sends) carries
`@Throws(SdkException::class)`: without it Kotlin/Native 2.4.0 exports the method with no `error:`
parameter, and a refusal terminates a Swift caller's process, while with it Swift calls `try
receiver.parseZoneCreated(request:)` and catches the refusal. A Swift caller of the framework did,
with a receiver whose constructor then took each value, and the check as a closure of the request
and the `InboundCheck` returning `KotlinBoolean`, which was told `mutual_tls` for an operation
stating `[{http_basic}, {mutual_tls}]` once the basic credentials were wrong, and not called when
they were right, and which for `[{oauth2: [read], api_key}, {oauth2: [admin]}]` read `alternative`
as an `Int32` and `scopes` as `[String]` and passed and refused the three requests Go's did
([Go](../go/operations.md#operations-the-api-sends)). Handing the receiver a function to read the
body through would not serve Swift either: a suspending one exports as `KotlinSuspendFunction1`,
which no Swift closure is.

## No value class

No type a Multiplatform SDK declares is a value class. An open enum and a flags enum
([enums](types.md#enums)) and the runtime's `Decimal` ([exact
numbers](multiplatform.md#exact-numbers-and-times)) are each a final class holding one value, with a
generated `equals`, `hashCode` and `toString` over it and a serializer that writes the value as its
wire form, never as an object holding it. Kotlin/JVM makes each enum one for reasons of its own, so
the two targets have one form.

The Objective-C export gives a value class no declaration. Measured with Kotlin/Native 2.4.0 and
Swift 6.2.3, a `value class Status(val wire: String)` was absent from the framework's header and
every position of its type was `id`, `Any` in Swift, or the underlying number's own type, so a Swift
caller passed the string `"active"` or the number 7 where the Kotlin signature asks a `Status` or a
flags enum, and reached no constant of either companion. As final classes each was a class of the
header that a Swift caller named, constructed and compared with `==`, two equal ones were one
element of a `Set`, the constants were reached through `companion`, a kept unlisted member was read
through `wire`, and the wrong argument types no longer compiled. Through Gradle on macOS arm64
(kotlinx-serialization-json 1.11.0), a model holding one of each encoded them as
`"status":"active"`, `"perms":3` and `"price":0.10`, and a map keyed by the enum's class under the
member's text, and decoded back equal; the same class left `@Serializable` with no serializer of its
own encoded as `{"wire":"active"}`. T-58 holds this.
