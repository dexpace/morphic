# Unions in Kotlin

What holds on every target is in [unions](../../refine/unions.md). M3b builds what follows; a union
in M3a is a coded degrade ([milestones](../../milestones.md)).

A union is a sealed interface with one wrapper class nested in it for each variant, so a `when` over
one is exhaustive:

```kotlin
@Serializable(with = Payment.Companion.Codec::class)
sealed interface Payment {
    class Card(val value: Card2) : Payment          // import com.example.Card as Card2
    class Bank(val value: BankTransfer) : Payment
    class Unknown(val value: JsonElement) : Payment // an open union's fallback

    companion object {
        fun card(value: Card2): Payment = Payment.Card(value)
        fun bank(value: BankTransfer): Payment = Payment.Bank(value)
        @PublishedApi internal object Codec : KSerializer<Payment> { … }
    }
}
```

- **A wrapper, and never the variant itself.** Only a class of the interface's own package and
  module can implement it, a model several unions hold would declare each as a supertype, and a
  string or a list has no declaration to do so in.
- **Each wrapper compares by its value**, and its `toString` shows `[REDACTED]` for a variant the
  union redacts and for each element, key and value whose type is sensitive, and `Unknown`'s for its
  whole value where any variant is or holds a redacted position
  ([redaction](../../refine/redaction.md#a-redacted-value)).
- **A wrapper takes its variant's name**, most often the name of the type it wraps, so the union's
  file imports that type under a name of its own ([imports](naming.md#imports)).
- **A wrapper copies a list, a map or a `JsonElement` it is given**, as a model's `build` does
  ([models](models.md#the-model-class-and-its-builder)), into one that refuses a change, so
  the hash and the depth it records hold.
- **The codec is named on the interface**, so any `Json` decodes a union, a caller's own included.
  It is an object of the companion's, since an interface nests none that is `internal` ("modifier
  'internal' is not applicable inside 'interface'"), and there it meets no variant: one named
  `Codec` compiled beside it (Kotlin 2.4.0).

## The fallback

The fallback ([the shared rule](../../refine/unions.md#a-value-no-variant-recognizes)) is
`Payment.Unknown`, holding a `JsonElement`, which it writes as [every JSON
value](types.md#a-json-value) is. It has no factory.

## Discriminators

The serializer writes a variant's tag as [the shared
rule](../../refine/unions.md#the-tag-a-variants-value-carries) says. A model's properties are
`val`s, so it encodes a variant with one own tag to a `JsonObject` under the encoder's `Json` and
writes that object with the tag at its member, in the member's place or first where the object has
none. A variant with several tags or none, and a base's own shape that leaves the member optional,
is written as it is once its tag is checked. T-56 holds this section.

## An inclusive union

An inclusive union ([the shared rule](../../refine/unions.md#a-value-several-variants-admit)) is a
final class with a nullable property per variant, named by the variant as its wrapper class is, and
`unknown: JsonElement?` on an open one. It is built through a `Builder` and compares as a
[model](models.md#the-model-class-and-its-builder) does, so a variant the spec adds is a new
`var`.

The serializer reads the value once as a `JsonElement`, decides which variants admit it by a check
generated from the IR, and decodes each that does from that element through the variant's own
serializer, as [Go's codec](../go/unions.md#an-inclusive-union) does. The outermost inclusive union
of a decode derives a `Json` whose module carries the decode's memo as a contextual entry, an
`IdentityHashMap` keyed by the element and the type, and decodes the variants under it. A nested
union finds the memo there, so an element one variant decoded is handed to the next without being
walked, and the decode is linear in the value. A free-form variant set beside others is given the
element with what they hold taken out ([the shared
rule](../../refine/unions.md#a-value-several-variants-admit)). Supplying the union through
`@Contextual` fields instead would fail under a caller's own `Json`, whose module holds no such
entry.

It encodes the merge, and checks that the set properties [admit it
together](../../refine/unions.md#variant-admission). `validate()` passes when a set property's does,
reports every set property's failures when none does, and reports a value with no property set.
`toString` redacts a member any set property redacts, in every property it renders.
